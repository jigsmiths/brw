package sandbox

import (
	"os/exec"
	"testing"
)

func statusOfShell(t *testing.T, script string) Status {
	t.Helper()
	status, err := statusOf(exec.Command("/bin/sh", "-c", script).Run())
	if err != nil {
		t.Fatal(err)
	}
	return status
}

func TestStatusDistinguishesExitsFromSignals(t *testing.T) {
	for _, tt := range []struct {
		script      string
		success     bool
		interrupted bool
		reason      string
	}{
		{"exit 0", true, false, "exited with 0"},
		{"exit 3", false, false, "exited with 3"},
		{"exit 130", false, true, "exited with 130"},
		{"kill -INT $$", false, true, "was terminated by uncaught signal INT"},
		{"kill -TERM $$", false, false, "was terminated by uncaught signal TERM"},
		{"kill -KILL $$", false, false, "was terminated by uncaught signal KILL"},
	} {
		status := statusOfShell(t, tt.script)
		if status.Success() != tt.success || status.Interrupted() != tt.interrupted || status.Reason() != tt.reason {
			t.Errorf("%q: success %v, interrupted %v, reason %q; want %v, %v, %q",
				tt.script, status.Success(), status.Interrupted(), status.Reason(), tt.success, tt.interrupted, tt.reason)
		}
	}
}

func TestStatusOfAFailureToStartIsAnError(t *testing.T) {
	if _, err := statusOf(exec.Command("/nonexistent/brw-test").Run()); err == nil {
		t.Error("a command that could not start has no status")
	}
}
