package poststep

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
)

func regexpStep(t *testing.T, f *sudoFixture, file, before, after string, options int, extra string) error {
	t.Helper()
	b, _ := json.Marshal(before)
	a, _ := json.Marshal(after)
	return f.inreplace(file, fmt.Sprintf(`,"regexp":true,"regexp_options":%d,"before":%s,"after":%s%s`, options, b, a, extra))
}

func TestInreplaceRunsRubyRegexpFeatures(t *testing.T) {
	tests := []struct {
		name, text, before, after string
		options                   int
		extra                     string
		want                      string
	}{
		{"lookbehind", "foo=1 bar=1", `(?<=foo=)1`, "2", 0, "", "foo=2 bar=1"},
		{"negative lookbehind", "foo=1 bar=1", `(?<!foo=)1`, "2", 0, "", "foo=1 bar=2"},
		{"lookahead", "a1 b2", `[a-z](?=2)`, "X", 0, "", "a1 X2"},
		{"backreference", "the the cat", `\b(\w+) \1\b`, `\1`, 0, "", "the cat"},
		{"named backreference", "xx yz", `(?<c>.)\k<c>`, `[\k<c>]`, 0, "", "[x] yz"},
		{"atomic group", "aaab", `(?>a+)b`, "X", 0, "", "X"},
		{"possessive does not backtrack", "aaa", `a++a`, "X", 0, `,"skip_audit":true`, "aaa"},
		{"possessive", "aaab", `a++b`, "X", 0, "", "X"},
		{"conditional", "(a) a", `(\()?a(?(1)\))`, "X", 0, "", "X X"},
		{"posix bracket", "ab1_", `[[:alpha:]]+`, "X", 0, "", "X1_"},
		{"ignore case with lookbehind", "Foo=1", `(?<=foo=)1`, "2", int(1), "", "Foo=2"},
		{"first only", "a1 a1", `(?<=a)1`, "X", 0, `,"first_only":true`, "aX a1"},
		{"empty matches advance like ruby", "abc", `b*`, "-", 0, "", "-a--c-"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newSudoFixture(t)
			file := f.touch("conf")
			if err := os.WriteFile(file, []byte(tt.text), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := regexpStep(t, f, file, tt.before, tt.after, tt.options, tt.extra); err != nil {
				t.Fatal(err)
			}
			if got := f.slurp(file); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestInreplaceStringPatternsExpandReplacementEscapes(t *testing.T) {
	f := newSudoFixture(t)
	file := f.touch("conf")
	if err := os.WriteFile(file, []byte("a.c"), 0o644); err != nil {
		t.Fatal(err)
	}
	f.mustRun(fmt.Sprintf(`[{"type":"inreplace","path":%s,"before":"a.c","after":"[\\0]"}]`, f.spec(file)))
	if got := f.slurp(file); got != "[a.c]" {
		t.Errorf("got %q", got)
	}
}

func TestInreplaceRegexpErrorsAreRubys(t *testing.T) {
	f := newSudoFixture(t)
	file := f.touch("conf")
	err := regexpStep(t, f, file, `(?<=a*)b`, "x", 1, "")
	want := "invalid pattern in look-behind: /(?<=a*)b/i"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("err = %v, want %q", err, want)
	}
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	err = regexpStep(t, f, file, `x`, `\k<nope>`, 0, "")
	want = "undefined group name reference: nope"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("err = %v, want %q", err, want)
	}
}

func TestInreplaceMissAuditShowsTheRubyRegexp(t *testing.T) {
	f := newSudoFixture(t)
	file := f.touch("conf")
	err := regexpStep(t, f, file, `(?<=a)b/c`, "x", 0, "")
	want := "  expected replacement of /(?<=a)b\\/c/ with \"x\"\n"
	if err == nil || !strings.HasSuffix(err.Error(), want) {
		t.Errorf("err = %q, want it to end with %q", err, want)
	}
}
