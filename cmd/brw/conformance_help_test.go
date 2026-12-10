package main

import (
	"regexp"
	"strings"
	"testing"
)

var brewWord = regexp.MustCompile(`\b(brew|Homebrew)\b(\.sh)?`)

func TestConformanceHelp(t *testing.T) {
	e := conformanceEnv(t)
	for _, cmd := range helpCommandNames {
		// doctor's help drops --audit-debug and names the checks brw skips.
		if cmd == "version" || cmd == "tag" || cmd == "doctor" {
			continue
		}
		want, ok := brew(t, "help", cmd)
		if !ok {
			t.Errorf("brew help %s failed", cmd)
			continue
		}
		got, err := runCmd(t, e, "help", cmd)
		if err != nil {
			t.Fatal(err)
		}
		same(t, "help "+cmd, got, brwWording(want))
	}
}

func brwWording(text string) string {
	return brewWord.ReplaceAllStringFunc(text, func(m string) string {
		if strings.HasSuffix(m, ".sh") {
			return m
		}
		return "brw"
	})
}
