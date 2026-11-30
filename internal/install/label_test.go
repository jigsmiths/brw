package install

import (
	"bytes"
	"testing"
)

func TestWarnfFollowsBrewColour(t *testing.T) {
	t.Setenv("HOMEBREW_NO_COLOR", "")
	t.Setenv("NO_COLOR", "")
	t.Setenv("HOMEBREW_COLOR", "1")
	var w bytes.Buffer
	in := &Installer{Log: &w}
	in.warnf("careful %d", 1)
	if want := "\x1b[33mWarning:\x1b[0m careful 1\n"; w.String() != want {
		t.Errorf("got %q, want %q", w.String(), want)
	}
}
