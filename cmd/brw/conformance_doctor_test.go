package main

import (
	"bytes"
	"os"
	osexec "os/exec"
	"strings"
	"testing"
)

func TestConformanceDoctor(t *testing.T) {
	e := conformanceEnv(t)
	for _, check := range []string{
		"check_for_unlinked_but_not_keg_only",
		"check_for_unreadable_installed_formula",
		"check_for_broken_symlinks",
		"check_missing_deps",
	} {
		cmd := osexec.Command("brew", "doctor", check)
		cmd.Env = append(os.Environ(), "HOMEBREW_NO_AUTO_UPDATE=1", "HOMEBREW_NO_ENV_HINTS=1", "HOMEBREW_NO_COLOR=1")
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		_ = cmd.Run()
		want := strings.NewReplacer("`brew ", "`brw ", "  brew ", "  brw ").Replace(stderr.String())
		if i := strings.Index(want, "Warning: "); i >= 0 {
			want = want[i:]
		} else {
			want = ""
		}

		e.err = &bytes.Buffer{}
		_, _ = runCmd(t, e, "doctor", check)
		got := e.err.(*bytes.Buffer).String()
		if i := strings.Index(got, "\nWarning: "); i >= 0 {
			got = got[i+1:]
		} else {
			got = ""
		}
		same(t, check, got, want)
	}
}
