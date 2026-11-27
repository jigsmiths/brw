package poststep

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"syscall"
	"testing"

	"github.com/jigsmiths/brw/internal/sandbox"
)

// reportsBeforeEnding has every sandboxed command send the parent a child error report, then end as status says.
func (f *sandboxFixture) reportsBeforeEnding(status sandbox.Status, class, message string) {
	f.ctx.SandboxPolicy.Available = func() bool { return true }
	f.ctx.SandboxPolicy.Execute = func(_ context.Context, s sandbox.Spec) (sandbox.Status, error) {
		var socket string
		for _, kv := range s.Env {
			if v, ok := strings.CutPrefix(kv, errorPipeEnv+"="); ok {
				socket = v
			}
		}
		conn, err := net.Dial("unix", socket)
		if err != nil {
			return sandbox.Status{}, err
		}
		defer func() { _ = conn.Close() }()
		if _, err := bufio.NewReader(conn).ReadString('\n'); err != nil {
			return sandbox.Status{}, err
		}
		report, _ := json.Marshal(map[string]string{"json_class": class, "m": message})
		_, err = fmt.Fprintf(conn, "%s\n", report)
		return status, err
	}
}

func TestAChildThatFailsEndsWithBrewsExecutionFailure(t *testing.T) {
	for name, tt := range map[string]struct {
		status sandbox.Status
		reason string
	}{
		"exit":   {sandbox.Status{Code: 3}, "exited with 3."},
		"signal": {sandbox.Status{Signaled: true, Signal: syscall.SIGTERM}, "was terminated by uncaught signal TERM."},
	} {
		t.Run(name, func(t *testing.T) {
			f := newSandboxFixture(t)
			f.endsWith(childOutcome{status: tt.status})
			err := f.runSteps(true)
			if err == nil || !strings.HasPrefix(err.Error(), "Failure while executing; `/usr/bin/sandbox-exec -p ") || !strings.HasSuffix(err.Error(), "` "+tt.reason) {
				t.Errorf("err = %v", err)
			}
		})
	}
}

func TestACommandWithSpacesIsShellJoinedInTheFailure(t *testing.T) {
	f := newSandboxFixture(t)
	f.endsWith(childOutcome{status: sandbox.Status{Code: 1}})
	err := f.runSteps(true)
	if err == nil || !strings.Contains(err.Error(), `-p \(version\ 1\)`) {
		t.Errorf("the profile should be shell escaped as Array#shelljoin does it: %v", err)
	}
}

func TestAnInterruptedChildIsAnInterrupt(t *testing.T) {
	for name, status := range map[string]sandbox.Status{
		"exit 130": {Code: 130},
		"SIGINT":   {Signaled: true, Signal: syscall.SIGINT},
	} {
		t.Run(name, func(t *testing.T) {
			f := newSandboxFixture(t)
			f.endsWith(childOutcome{status: status})
			if err := f.runSteps(true); !errors.Is(err, ErrInterrupted) {
				t.Errorf("err = %v", err)
			}
		})
	}
}

func TestAnInterruptBeatsTheErrorTheChildReported(t *testing.T) {
	f := newSandboxFixture(t)
	f.reportsBeforeEnding(sandbox.Status{Code: 130}, "Interrupt", "")
	if err := f.runSteps(true); !errors.Is(err, ErrInterrupted) {
		t.Errorf("err = %v, want an interrupt", err)
	}
}

func TestAReportedErrorBeatsTheStatus(t *testing.T) {
	f := newSandboxFixture(t)
	f.reportsBeforeEnding(sandbox.Status{Code: 1}, "RuntimeError", "boom")
	want := "An exception occurred within a child process:\n  RuntimeError: boom"
	if err := f.runSteps(true); err == nil || err.Error() != want {
		t.Errorf("err = %q, want %q", err, want)
	}
}

func TestSandboxLogShowsWithEitherVerboseFlagOrEnvironment(t *testing.T) {
	for _, tt := range []struct {
		flag bool
		env  string
		want bool
	}{{false, "", false}, {true, "", true}, {false, "1", true}, {false, "0", false}} {
		t.Setenv("HOMEBREW_VERBOSE", tt.env)
		if got := (SandboxPolicy{Verbose: tt.flag}).verbose(); got != tt.want {
			t.Errorf("flag %v, HOMEBREW_VERBOSE=%q: %v, want %v", tt.flag, tt.env, got, tt.want)
		}
	}
}
