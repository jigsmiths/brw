package cask

import (
	"bytes"
	"testing"
)

func TestInstallerLabelsFollowBrewColour(t *testing.T) {
	t.Setenv("HOMEBREW_NO_COLOR", "")
	t.Setenv("NO_COLOR", "")
	t.Setenv("HOMEBREW_COLOR", "1")
	var w bytes.Buffer
	in := &Installer{Warn: &w}
	in.warnf("careful %d", 1)
	in.errorf("broken")
	if want := "\x1b[33mWarning:\x1b[0m careful 1\n\x1b[31mError:\x1b[0m broken\n"; w.String() != want {
		t.Errorf("got %q, want %q", w.String(), want)
	}
}
