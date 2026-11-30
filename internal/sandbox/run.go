package sandbox

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"syscall"

	"github.com/jigsmiths/brw/internal/sudo"
)

const interruptExitCode = 130

// Spec is one command to run under a profile; the executable is left open on InheritanceFD for the child to find.
// On macOS the child runs on a pseudo-terminal, so its stdout and stderr arrive merged on Stdout.
type Spec struct {
	Profile     string
	Exe         string
	Args        []string
	Env         []string
	Dir         string
	Stdin       io.Reader
	PassStdin   bool
	Stdout      io.Writer
	Stderr      io.Writer
	Disclaim    bool
	DisclaimVia []string
}

func (s Spec) Argv() []string {
	argv := append([]string{Exec, "-p", s.Profile, s.Exe}, s.Args...)
	if s.Disclaim {
		return append(slices.Clone(s.DisclaimVia), argv...)
	}
	return argv
}

type Status struct {
	Code     int
	Signal   syscall.Signal
	Signaled bool
}

func (s Status) Success() bool { return !s.Signaled && s.Code == 0 }

func (s Status) Interrupted() bool {
	if s.Signaled {
		return s.Signal == syscall.SIGINT
	}
	return s.Code == interruptExitCode
}

func (s Status) Reason() string {
	if s.Signaled {
		return "was terminated by uncaught signal " + sudo.SignalName(s.Signal)
	}
	return fmt.Sprintf("exited with %d", s.Code)
}

func statusOf(err error) (Status, error) {
	if err == nil {
		return Status{}, nil
	}
	exitErr, ok := errors.AsType[*exec.ExitError](err)
	if !ok {
		return Status{}, err
	}
	if ws, ok := exitErr.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return Status{Signaled: true, Signal: ws.Signal()}, nil
	}
	return Status{Code: exitErr.ExitCode()}, nil
}

func passInterrupt(cmd *exec.Cmd) (stop func()) {
	interrupts := make(chan os.Signal, 1)
	signal.Notify(interrupts, os.Interrupt)
	finished := make(chan struct{})
	go func() {
		for {
			select {
			case <-interrupts:
				_ = cmd.Process.Signal(os.Interrupt)
			case <-finished:
				return
			}
		}
	}()
	return func() { signal.Stop(interrupts); close(finished) }
}

func Run(ctx context.Context, s Spec) (Status, error) {
	exe, err := os.Open(s.Exe)
	if err != nil {
		return Status{}, err
	}
	defer func() { _ = exe.Close() }()
	argv := s.Argv()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Env, cmd.Dir = s.Env, s.Dir
	cmd.ExtraFiles = make([]*os.File, InheritanceFD-2)
	cmd.ExtraFiles[InheritanceFD-3] = exe
	return statusOf(execute(cmd, s))
}
