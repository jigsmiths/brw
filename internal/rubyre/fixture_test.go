package rubyre

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
)

// Expected results in testdata come from Ruby (see testdata/gen); the tests never run Ruby.
type fixtureCase struct {
	P       string `json:"p"`
	O       int    `json:"o"`
	In      string `json:"in"`
	R       string `json:"r"`
	G       bool   `json:"g"`
	Str     bool   `json:"str"`
	Want    string `json:"want"`
	Changed bool   `json:"changed"`
	Err     string `json:"err"`
}

func loadFixtures(t *testing.T, path string) []fixtureCase {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	var out []fixtureCase
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<24)
	for sc.Scan() {
		var c fixtureCase
		if err := json.Unmarshal(sc.Bytes(), &c); err != nil {
			t.Fatal(err)
		}
		out = append(out, c)
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func evaluateCase(c fixtureCase) (out string, changed bool, errText string) {
	var err error
	if c.Str {
		out, changed, err = ReplaceString(c.In, c.P, c.R, c.G)
	} else {
		var re *Regexp
		re, err = Compile(c.P, Options(c.O))
		if err == nil {
			out, changed, err = re.Replace(c.In, c.R, c.G)
		}
	}
	if err == nil {
		return out, changed, ""
	}
	var ce *Error
	var rt *RuntimeError
	switch {
	case errors.As(err, &ce):
		return "", false, "RegexpError: " + ce.Error()
	case errors.As(err, &rt):
		return "", false, rt.Error()
	case errors.Is(err, ErrInvalidUTF8):
		return "", false, "ArgumentError: invalid byte sequence in UTF-8"
	case errors.Is(err, ErrStepLimit):
		return "", false, "step limit"
	}
	return "", false, err.Error()
}

func errClass(s string) string {
	class, _, _ := strings.Cut(s, ":")
	return class
}

// knownDifferences are patterns where Ruby's answer comes from an Onigmo quirk that brw does not copy.
var knownDifferences = map[string]string{
	`s{1,2}(?i:(?<=ß.)+)`: "Onigmo mixes byte and character lengths for a case-insensitive ß in a look-behind",
}

func checkFixtures(t *testing.T, cases []fixtureCase, exactErrors bool) {
	t.Helper()
	bad := 0
	for i, c := range cases {
		if _, known := knownDifferences[c.P]; known {
			continue
		}
		out, changed, errText := evaluateCase(c)
		ok := false
		switch {
		case c.Err != "" || errText != "":
			if exactErrors {
				ok = c.Err == errText
			} else {
				ok = errClass(c.Err) == errClass(errText) && (c.Err != "") == (errText != "")
			}
		default:
			ok = out == c.Want && changed == c.Changed
		}
		if ok {
			continue
		}
		bad++
		if bad <= 40 {
			t.Errorf("case %d: /%s/ opts=%d str=%v in=%q repl=%q global=%v\n\tgot  %q changed=%v err=%q\n\twant %q changed=%v err=%q",
				i, c.P, c.O, c.Str, c.In, c.R, c.G, out, changed, errText, c.Want, c.Changed, c.Err)
		}
	}
	if bad > 0 {
		t.Errorf("%d of %d cases differ from Ruby", bad, len(cases))
	}
}

func TestRubyCases(t *testing.T) {
	checkFixtures(t, loadFixtures(t, "testdata/ruby_cases.jsonl"), true)
}

func TestRubySplit(t *testing.T) {
	f, err := os.Open("testdata/ruby_split.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	type splitCase struct {
		P    string   `json:"p"`
		O    int      `json:"o"`
		In   string   `json:"in"`
		Want []string `json:"want"`
		Err  string   `json:"err"`
	}
	sc := bufio.NewScanner(f)
	n := 0
	for sc.Scan() {
		var c splitCase
		if err := json.Unmarshal(sc.Bytes(), &c); err != nil {
			t.Fatal(err)
		}
		n++
		re, err := Compile(c.P, Options(c.O))
		if err != nil {
			if c.Err == "" {
				t.Errorf("/%s/ split %q: %v, want %q", c.P, c.In, err, c.Want)
			}
			continue
		}
		got, err := re.Split(c.In)
		if err != nil || c.Err != "" || !slices.Equal(got, c.Want) {
			t.Errorf("/%s/%d split %q = %q, %v; want %q %s", c.P, c.O, c.In, got, err, c.Want, c.Err)
		}
	}
	if n == 0 {
		t.Fatal("no split cases")
	}
}

func TestRubyFuzzSample(t *testing.T) {
	checkFixtures(t, loadFixtures(t, "testdata/ruby_fuzz.jsonl"), false)
}

// RUBYRE_FIXTURES names an extra JSONL file, for runs over larger generated corpora.
func TestRubyExtraFixtures(t *testing.T) {
	path := os.Getenv("RUBYRE_FIXTURES")
	if path == "" {
		t.Skip("RUBYRE_FIXTURES not set")
	}
	checkFixtures(t, loadFixtures(t, path), false)
}
