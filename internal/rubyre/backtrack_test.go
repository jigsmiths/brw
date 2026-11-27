package rubyre

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestCatastrophicPatternsFinishQuickly(t *testing.T) {
	aaa := strings.Repeat("a", 5000) + "b"
	tests := []struct {
		name, pattern, text string
	}{
		{"nested plus", `(a+)+$`, aaa},
		{"nested star with tail", `(?:a*)*c`, aaa},
		{"alternation overlap", `(?:a|aa)+$`, aaa},
		{"dot star pairs", `(.*a){12}x`, strings.Repeat("a", 1000)},
		{"optional chain", strings.Repeat("a?", 40) + strings.Repeat("a", 40) + "c", strings.Repeat("a", 40)},
		{"lazy overlap", `(a+?)+$`, aaa},
		{"atomic around", `(?>a+)+$`, aaa},
		{"class repeat", `(\w+\s?)+$`, strings.Repeat("word ", 2000) + "!"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			re, err := Compile(tt.pattern, 0)
			if err != nil {
				t.Fatal(err)
			}
			start := time.Now()
			m, err := re.Find(tt.text, 0)
			if err != nil {
				t.Fatalf("%v after %v", err, time.Since(start))
			}
			if m != nil {
				t.Errorf("unexpected match %v", m.Spans[0])
			}
			if d := time.Since(start); d > 5*time.Second {
				t.Errorf("took %v", d)
			}
		})
	}
}

func TestBackreferencePatternsHitTheStepLimitInsteadOfHanging(t *testing.T) {
	saved := baseStepLimit
	baseStepLimit = 1_000_000
	t.Cleanup(func() { baseStepLimit = saved })
	re, err := Compile(`^(a*)*\1b$`, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = re.Find(strings.Repeat("a", 40)+"cb", 0)
	if !errors.Is(err, ErrStepLimit) {
		t.Errorf("err = %v, want the step limit", err)
	}
}

func TestLargeInputsStayLinear(t *testing.T) {
	text := strings.Repeat("line of text with foo=1 and bar=2\n", 100_000)
	re, err := Compile(`(?<=foo=)\d`, 0)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	out, changed, err := re.Replace(text, "9", true)
	if err != nil || !changed || strings.Count(out, "foo=9") != 100_000 {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("3.4MB took %v", d)
	}
}
