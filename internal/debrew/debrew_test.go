package debrew

import (
	"bufio"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type session struct {
	console *Console
	out     bytes.Buffer
	shells  int
	shellFn shellFunc
}

func newSession(t *testing.T, input string) *session {
	t.Helper()
	s := &session{}
	s.console = &Console{
		In: bufio.NewReader(strings.NewReader(input)), Out: &s.out,
		Shell: func() error { s.shells++; return s.shellFn.call() },
	}
	return s
}

type shellFunc func() error

func (f shellFunc) call() error {
	if f == nil {
		return nil
	}
	return f()
}

var boom = &Exception{Class: "RuntimeError", Message: "boom", Backtrace: []string{"/tap/jq.rb:12:in 'install'", "/brew/formula.rb:1:in 'brew'"}}

const ignorableMenu = "1. raise\n2. ignore\n3. backtrace\n4. irb\n5. shell\nChoose an action: "

func TestRaiseEndsTheSessionAndPrintsWhatBrewPrints(t *testing.T) {
	s := newSession(t, "raise\n")
	d, err := s.console.Debug(boom)
	if err != nil || d != Raise {
		t.Fatalf("decision %v, err %v", d, err)
	}
	want := "/tap/jq.rb:12:in 'install'\nRuntimeError: boom\n" + ignorableMenu
	if s.out.String() != want {
		t.Errorf("output =\n%q\nwant\n%q", s.out.String(), want)
	}
}

func TestChoicesByNumberOrUniquePrefix(t *testing.T) {
	for input, want := range map[string]Decision{"1\n": Raise, "2\n": Ignore, "ig\n": Ignore, "r\n": Raise, "ra\n": Raise, "2abc\n": Ignore} {
		s := newSession(t, input)
		if d, err := s.console.Debug(boom); err != nil || d != want {
			t.Errorf("%q: decision %v, err %v, want %v", input, d, err, want)
		}
	}
}

func TestAnAmbiguousOrUnknownChoiceAsksAgain(t *testing.T) {
	s := newSession(t, "x\n\n6\n0\ni\n9\nraise\n")
	if d, err := s.console.Debug(boom); err != nil || d != Raise {
		t.Fatalf("decision %v, err %v", d, err)
	}
	got := s.out.String()
	for _, want := range []string{"No such option\n", "Multiple options match: raise ignore backtrace irb shell\n", "Multiple options match: ignore irb\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("output lacks %q:\n%s", want, got)
		}
	}
	if n := strings.Count(got, "Choose an action: "); n != 7 {
		t.Errorf("asked %d times, want 7: a number past the menu asks again without a word", n)
	}
}

func TestBacktraceListsItAndAsksAgain(t *testing.T) {
	s := newSession(t, "backtrace\nraise\n")
	if d, err := s.console.Debug(boom); err != nil || d != Raise {
		t.Fatalf("decision %v, err %v", d, err)
	}
	if !strings.Contains(s.out.String(), "Choose an action: /tap/jq.rb:12:in 'install'\n/brew/formula.rb:1:in 'brew'\n1. raise") {
		t.Errorf("output = %q", s.out.String())
	}
}

func TestAnExceptionWithoutABacktraceGetsABlankLine(t *testing.T) {
	s := newSession(t, "raise\n")
	if _, err := s.console.Debug(&Exception{Class: "RuntimeError", Message: "x"}); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(s.out.String(), "\nRuntimeError: x\n") {
		t.Errorf("output = %q: puts of nil is an empty line", s.out.String())
	}
}

func TestShellReturnsToTheMenu(t *testing.T) {
	s := newSession(t, "shell\nraise\n")
	if d, err := s.console.Debug(boom); err != nil || d != Raise || s.shells != 1 {
		t.Fatalf("decision %v, err %v, shells %d", d, err, s.shells)
	}
	if !strings.Contains(s.out.String(), "When you exit this shell, you will return to the menu.\n") {
		t.Errorf("output = %q", s.out.String())
	}
}

func TestAShellThatFailsReplacesTheException(t *testing.T) {
	s := newSession(t, "shell\n")
	s.shellFn = func() error { return errors.New("Aborted due to non-zero exit status (3)") }
	if _, err := s.console.Debug(boom); err == nil || err.Error() != "Aborted due to non-zero exit status (3)" {
		t.Errorf("err = %v", err)
	}
}

func TestIrbSaysItIsNotThereAndAsksAgain(t *testing.T) {
	s := newSession(t, "irb\nraise\n")
	if d, err := s.console.Debug(boom); err != nil || d != Raise {
		t.Fatalf("decision %v, err %v", d, err)
	}
	if !strings.Contains(s.out.String(), "brw has no Ruby, so it has no IRB session.\n") {
		t.Errorf("output = %q", s.out.String())
	}
}

func TestEndOfInputExitsWithStatusZero(t *testing.T) {
	s := newSession(t, "")
	_, err := s.console.Debug(boom)
	exit, ok := errors.AsType[ExitError](err)
	if !ok || exit.Code != 0 {
		t.Errorf("err = %v, want exit 0 as brew's $stdin.gets || exit", err)
	}
}

func TestAnExceptionIsOnlyDebuggedOnce(t *testing.T) {
	s := newSession(t, "ignore\n")
	if d, err := s.console.Debug(boom); err != nil || d != Ignore {
		t.Fatalf("decision %v, err %v", d, err)
	}
	s.out.Reset()
	if d, err := s.console.Debug(boom); err != nil || d != Raise || s.out.Len() != 0 {
		t.Errorf("the same exception again: decision %v, err %v, output %q", d, err, s.out.String())
	}
}

func TestColorOnlyWhenAsked(t *testing.T) {
	s := newSession(t, "raise\n")
	s.console.Color = true
	if _, err := s.console.Debug(boom); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(s.out.String(), "\x1b[31mRuntimeError:\x1b[0m boom\n") {
		t.Errorf("output = %q", s.out.String())
	}
}

func shellScript(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "shell")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestInteractiveShellRunsTheUsersShellWithTheTerminal(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "term")
	t.Setenv("SHELL", shellScript(t, `printf %s "$TERM" > `+marker))
	t.Setenv("HOMEBREW_TERM", "xterm-test")
	if err := InteractiveShell(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(marker); string(b) != "xterm-test" {
		t.Errorf("TERM = %q, want HOMEBREW_TERM", b)
	}
}

func TestInteractiveShellFallsBackToTermAndBash(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "term")
	t.Setenv("SHELL", shellScript(t, `printf %s "$TERM" > `+marker))
	t.Setenv("HOMEBREW_TERM", "")
	if err := os.Unsetenv("HOMEBREW_TERM"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TERM", "vt-test")
	if err := InteractiveShell(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(marker); string(b) != "vt-test" {
		t.Errorf("TERM = %q", b)
	}
}

func TestInteractiveShellFailureIsAnAbort(t *testing.T) {
	t.Setenv("SHELL", shellScript(t, "exit 3"))
	if err := InteractiveShell(); err == nil || err.Error() != "Aborted due to non-zero exit status (3)" {
		t.Errorf("err = %v", err)
	}
}

func TestInteractiveShellKilledBySignalIsReportedAsBrewInspectsIt(t *testing.T) {
	t.Setenv("SHELL", shellScript(t, "kill -KILL $$"))
	err := InteractiveShell()
	if err == nil || !strings.HasPrefix(err.Error(), "#<Process::Status: pid ") || !strings.HasSuffix(err.Error(), " SIGKILL (signal 9)>") {
		t.Errorf("err = %v", err)
	}
}
