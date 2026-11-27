package poststep

import (
	"context"
	"errors"
	"os"
	"strings"
	"syscall"
	"testing"

	"github.com/jigsmiths/brw/internal/sandbox"
)

type childOutcome struct {
	status sandbox.Status
	err    error
}

// endsWith has every sandboxed command end as outcome says and records the directory it ran in.
func (f *sandboxFixture) endsWith(outcome childOutcome) *[]string {
	var dirs []string
	f.ctx.SandboxPolicy.Available = func() bool { return true }
	f.ctx.SandboxPolicy.Execute = func(_ context.Context, s sandbox.Spec) (sandbox.Status, error) {
		dirs = append(dirs, s.Dir)
		return outcome.status, outcome.err
	}
	return &dirs
}

func (f *sandboxFixture) runSteps(cask bool) error {
	if !cask {
		f.ctx.Token = ""
	}
	return f.run(`[{"type":"touch","path":{"path":"/nowhere"}}]`)
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func TestDebugKeepsTheSandboxDirectoryOfAFailedFormulaStep(t *testing.T) {
	f := newSandboxFixture(t)
	dirs := f.endsWith(childOutcome{status: sandbox.Status{Code: 1}})
	f.ctx.SandboxPolicy.Debug = true
	if err := f.runSteps(false); err == nil {
		t.Fatal("the failing child did not fail the step")
	}
	if len(*dirs) != 1 || !exists((*dirs)[0]) {
		t.Fatalf("directory %v was not kept", *dirs)
	}
	if want := "==> Temporary files retained at:\n" + (*dirs)[0] + "\n"; !strings.Contains(f.log.String(), want) {
		t.Errorf("log = %q, want it to say %q", f.log.String(), want)
	}
}

func TestSandboxDirectoryIsKeptOnlyForADebuggedFormulaFailure(t *testing.T) {
	failed, interrupted := childOutcome{status: sandbox.Status{Code: 1}}, childOutcome{status: sandbox.Status{Signaled: true, Signal: syscall.SIGINT}}
	for name, tt := range map[string]struct {
		cask    bool
		debug   bool
		outcome childOutcome
		kept    bool
	}{
		"a failure without debug":               {outcome: failed},
		"a success with debug":                  {debug: true},
		"a failed formula with debug":           {debug: true, outcome: failed, kept: true},
		"an interrupted formula with debug":     {debug: true, outcome: interrupted, kept: true},
		"a child that did not start with debug": {debug: true, outcome: childOutcome{err: errors.New("no such file")}, kept: true},
		"a failed cask step with debug":         {cask: true, debug: true, outcome: failed},
		"an interrupted cask step with debug":   {cask: true, debug: true, outcome: interrupted},
		"a failed cask step":                    {cask: true, outcome: failed},
	} {
		t.Run(name, func(t *testing.T) {
			f := newSandboxFixture(t)
			dirs := f.endsWith(tt.outcome)
			f.ctx.SandboxPolicy.Debug = tt.debug
			_ = f.runSteps(tt.cask)
			if len(*dirs) != 1 {
				t.Fatalf("ran %d times", len(*dirs))
			}
			if got := exists((*dirs)[0]); got != tt.kept {
				t.Errorf("directory kept = %v, want %v", got, tt.kept)
			}
			if got := strings.Contains(f.log.String(), "Temporary files retained"); got != tt.kept {
				t.Errorf("said so = %v, want %v: %q", got, tt.kept, f.log.String())
			}
		})
	}
}
