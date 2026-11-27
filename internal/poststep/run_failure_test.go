package poststep

import (
	"strings"
	"testing"
)

func TestRunFailureIsSystemCommandsMessage(t *testing.T) {
	f := newFixture(t)
	f.write("var/fail", "#!/bin/sh\necho oops >&2\nexit 3\n", 0o755)
	err := f.run(`[{"type":"run","command":{"path":"` + f.abs("var/fail") + `"}}]`)
	if err == nil {
		t.Fatal("a failing command must fail the step")
	}
	msg := formulaStepPrefix.ReplaceAllString(err.Error(), "")
	want := "exited with 3. Here's the output:\noops\n"
	if !strings.HasPrefix(msg, "Failure while executing; `/usr/bin/env "+f.abs("var/fail")+"` ") || !strings.HasSuffix(msg, want) {
		t.Errorf("error = %q", msg)
	}
}

func TestWarnStepAndFailureMessageGoToTheErrorStream(t *testing.T) {
	f := newSudoFixture(t)
	f.pauses(t)
	f.stub.err = commandFailure(t)
	var out, warnings strings.Builder
	f.ctx.Log, f.ctx.Err = &out, &warnings
	f.mustRun(`[{"type":"warn","message":"careful {{name}}"},
		{"type":"terminate_process","name":"x","notices":["stopping {{name}}"],"failure_message":"could not stop {{name}}"}]`)
	if got, want := warnings.String(), "Warning: careful pkg\nWarning: could not stop pkg\n"; got != want {
		t.Errorf("warnings = %q, want %q", got, want)
	}
	if got, want := out.String(), "==> stopping pkg\n"; got != want {
		t.Errorf("output = %q, want %q", got, want)
	}
}

func TestRunStdinPathMissingIsRubys(t *testing.T) {
	f := newFixture(t)
	step := `[{"type":"run","command":{"path":"/usr/bin/true"},"stdin_path":{"path":"` + f.abs("var/none") + `"}}]`
	if got, want := f.specErr(step), "No such file or directory @ rb_sysopen - "+f.abs("var/none"); got != want {
		t.Errorf("error = %q, want %q", got, want)
	}
}

func TestSetPermissionsFailureIsSystemCommandsMessage(t *testing.T) {
	f := newFixture(t)
	f.write("var/file", "", 0o644)
	msg := f.specErr(`[{"type":"set_permissions","permissions":"not-a-mode","paths":[{"path":"` + f.abs("var/file") + `"}]}]`)
	if !strings.HasPrefix(msg, "Failure while executing; `/usr/bin/env chmod -R -- not-a-mode ") || !strings.Contains(msg, "exited with 1. Here's the output:\n") {
		t.Errorf("error = %q", msg)
	}
}
