package rubyre

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestInspectAndToSMatchRuby(t *testing.T) {
	tests := []struct {
		src        string
		opts       Options
		inspect    string
		toS        string
		errMessage string
	}{
		{"a/b", Multiline | IgnoreCase, `/a\/b/mi`, `(?mi-x:a\/b)`, ""},
		{`a\/b`, 0, `/a\/b/`, `(?-mix:a\/b)`, ""},
		{"x\ny", 0, "/x\ny/", "(?-mix:x\ny)", ""},
		{"é\x01", Multiline | IgnoreCase | Extended, `/é\x01/mix`, `(?mix:é\x01)`, ""},
		{"tab\t", Extended, "/tab\t/x", "(?x-mi:tab\t)", ""},
		{`(?<=a*)b`, IgnoreCase, `/(?<=a*)b/i`, `(?i-mx:(?<=a*)b)`, "invalid pattern in look-behind: /(?<=a*)b/i"},
	}
	for _, tt := range tests {
		if got := Inspect(tt.src, tt.opts); got != tt.inspect {
			t.Errorf("Inspect(%q) = %s, want %s", tt.src, got, tt.inspect)
		}
		if got := ToS(tt.src, tt.opts); got != tt.toS {
			t.Errorf("ToS(%q) = %s, want %s", tt.src, got, tt.toS)
		}
		if tt.errMessage != "" {
			_, err := Compile(tt.src, tt.opts)
			if err == nil || err.Error() != tt.errMessage {
				t.Errorf("Compile(%q) error = %v, want %q", tt.src, err, tt.errMessage)
			}
		}
	}
}

func TestCompileErrorsCarryTheRubyMessage(t *testing.T) {
	_, err := Compile(`(a`, 0)
	var ce *Error
	if !errors.As(err, &ce) || ce.Msg != "end pattern with unmatched parenthesis" {
		t.Errorf("err = %v", err)
	}
}

func TestGroupsAndNames(t *testing.T) {
	re, err := Compile(`(?<year>\d+)-(?<month>\d+)(?<year>x)?`, 0)
	if err != nil {
		t.Fatal(err)
	}
	if re.NumGroups() != 3 || !slices.Equal(re.GroupNames(), []string{"year", "month"}) {
		t.Errorf("groups = %d, names = %v", re.NumGroups(), re.GroupNames())
	}
	plain, err := Compile(`(a)(?<n>b)(c)`, 0)
	if err != nil {
		t.Fatal(err)
	}
	if plain.NumGroups() != 1 {
		t.Errorf("plain groups stop capturing once a group is named: got %d", plain.NumGroups())
	}
}

func TestFindReportsSpansAndKeep(t *testing.T) {
	re, err := Compile(`(a)(x)?b\Kc`, 0)
	if err != nil {
		t.Fatal(err)
	}
	m, err := re.Find("zabc", 0)
	if err != nil || m == nil {
		t.Fatalf("m = %v, err = %v", m, err)
	}
	want := []Span{{3, 4, true}, {1, 2, true}, {0, 0, false}}
	if !slices.Equal(m.Spans, want) {
		t.Errorf("spans = %v, want %v", m.Spans, want)
	}
	if m, _ := re.Find("zabc", 4); m != nil {
		t.Errorf("no match is expected after the end: %v", m)
	}
}

func TestInvalidUTF8IsRubysError(t *testing.T) {
	re, err := Compile(`a`, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := re.Replace("\xff", "b", true); !errors.Is(err, ErrInvalidUTF8) {
		t.Errorf("err = %v", err)
	}
	if out, changed, err := ReplaceString("\xffa", "a", "b", true); err != nil || !changed || out != "\xffb" {
		t.Errorf("string patterns work on bytes: %q %v %v", out, changed, err)
	}
}

func TestReplacementErrors(t *testing.T) {
	re, err := Compile(`(?<n>b)`, 0)
	if err != nil {
		t.Fatal(err)
	}
	for repl, want := range map[string]string{
		`\k<x>`: "IndexError: undefined group name reference: x",
		`\k<n`:  "RuntimeError: invalid group name reference format",
	} {
		_, _, err := re.Replace("abc", repl, true)
		if err == nil || err.Error() != want {
			t.Errorf("%q: err = %v, want %q", repl, err, want)
		}
	}
}

func TestNestLevelBackreferenceWithoutRecursion(t *testing.T) {
	same, err := Compile(`(?<a>x)\k<a+0>`, 0)
	if err != nil {
		t.Fatal(err)
	}
	if m, _ := same.Find("xx", 0); m == nil {
		t.Error("level 0 reads the capture of the current level")
	}
	deeper, err := Compile(`(?<a>x)\k<a+1>`, 0)
	if err != nil {
		t.Fatal(err)
	}
	if m, _ := deeper.Find("xx", 0); m != nil {
		t.Error("nothing is captured one level deeper without a call")
	}
}

func TestNeverEndingRecursionIsRefused(t *testing.T) {
	for _, src := range []string{`\g<0>`, `(?<a>\g<a>)`, `a\g<0>b`, `(?<a>\g<b>)(?<b>\g<a>)`} {
		if _, err := Compile(src, 0); err == nil || !strings.Contains(err.Error(), "never ending recursion") {
			t.Errorf("%s: err = %v", src, err)
		}
	}
	if _, err := Compile(`(?<p>\((?:[^()]|\g<p>)*\))`, 0); err != nil {
		t.Errorf("recursion with a way out is fine: %v", err)
	}
}

func TestPropertyNamesIgnoreCaseAndSeparators(t *testing.T) {
	for _, name := range []string{"Lu", "lu", "Uppercase_Letter", "uppercase letter", "UPPERCASE-LETTER", "Greek", "In_Basic_Latin", "Age=6.0", "Emoji", "Zzzz"} {
		if _, ok := propertyRanges(name); !ok {
			t.Errorf("\\p{%s} is not known", name)
		}
	}
	if _, ok := propertyRanges("NotAProperty"); ok {
		t.Error("unknown names are refused")
	}
}
