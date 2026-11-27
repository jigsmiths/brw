// Package debrew is brew's debugging menu, which --debug offers when a formula's install raises.
package debrew

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/jigsmiths/brw/internal/sudo"
)

type Decision int

const (
	Raise Decision = iota + 1
	Ignore
)

// ExitError ends brw without a message, as Kernel#exit does when the menu finds no more input.
type ExitError struct{ Code int }

func (e ExitError) Error() string { return "exit " + strconv.Itoa(e.Code) }

// Exception is what the menu shows of a raised error; Backtrace's first line is the place it was raised.
type Exception struct {
	Class     string
	Message   string
	Backtrace []string
}

const (
	prompt     = "Choose an action: "
	redCode    = "\x1b[31m"
	resetCode  = "\x1b[0m"
	noRubyText = "brw has no Ruby, so it has no IRB session."
)

type entry struct {
	name   string
	choose func() (Decision, bool, error)
}

type Console struct {
	In    *bufio.Reader
	Out   io.Writer
	Shell func() error
	Color bool

	debugged []*Exception
}

// Debug is Debrew.debug: the menu runs until the user raises, ignores, or leaves the session.
func (c *Console) Debug(e *Exception) (Decision, error) {
	if slices.Contains(c.debugged, e) {
		return Raise, nil
	}
	c.debugged = append(c.debugged, e)
	c.puts(firstOf(e.Backtrace))
	c.puts(c.label(e))
	for {
		decision, done, err := c.choose(c.entries(e))
		if done || err != nil {
			return decision, err
		}
	}
}

func firstOf(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	return lines[0]
}

func (c *Console) label(e *Exception) string {
	if c.Color {
		return redCode + e.Class + ":" + resetCode + " " + e.Message
	}
	return e.Class + ": " + e.Message
}

func (c *Console) puts(lines ...string) {
	for _, l := range lines {
		_, _ = fmt.Fprintln(c.Out, l)
	}
}

func (c *Console) entries(e *Exception) []entry {
	return []entry{
		{"raise", func() (Decision, bool, error) { return Raise, true, nil }},
		{"ignore", func() (Decision, bool, error) { return Ignore, true, nil }},
		{"backtrace", func() (Decision, bool, error) { c.puts(e.Backtrace...); return 0, false, nil }},
		{"irb", func() (Decision, bool, error) { c.puts(noRubyText); return 0, false, nil }},
		{"shell", func() (Decision, bool, error) {
			c.puts("When you exit this shell, you will return to the menu.")
			return 0, false, c.Shell()
		}},
	}
}

// choose is Debrew::Menu.choose; an out of range number is asked again without a word.
func (c *Console) choose(entries []entry) (Decision, bool, error) {
	for {
		for i, e := range entries {
			c.puts(fmt.Sprintf("%d. %s", i+1, e.name))
		}
		_, _ = fmt.Fprint(c.Out, prompt)
		line, err := c.In.ReadString('\n')
		if err != nil && line == "" {
			return 0, false, ExitError{}
		}
		input := strings.TrimSuffix(line, "\n")
		if n := leadingInt(input); n > 0 {
			if n <= len(entries) {
				return entries[n-1].choose()
			}
			continue
		}
		var possible []entry
		for _, e := range entries {
			if strings.HasPrefix(e.name, input) {
				possible = append(possible, e)
			}
		}
		switch len(possible) {
		case 0:
			c.puts("No such option")
		case 1:
			return possible[0].choose()
		default:
			names := make([]string, len(possible))
			for i, e := range possible {
				names[i] = e.name
			}
			c.puts("Multiple options match: " + strings.Join(names, " "))
		}
	}
}

// leadingInt is String#to_i.
func leadingInt(s string) int {
	s = strings.TrimLeft(s, " \t\n\v\f\r")
	end := 0
	for end < len(s) && (s[end] >= '0' && s[end] <= '9' || end == 0 && (s[end] == '-' || s[end] == '+')) {
		end++
	}
	n, _ := strconv.Atoi(s[:end])
	return n
}

const defaultShell = "/bin/bash"

// InteractiveShell is Utils::Shell.interactive: the user's shell, until it exits.
func InteractiveShell() error {
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = defaultShell
	}
	prepareZsh(shell)
	term := os.Getenv("HOMEBREW_TERM")
	if term == "" {
		term = os.Getenv("TERM")
	}
	cmd := exec.Command(shell)
	cmd.Env = append(os.Environ(), "TERM="+term)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	err := cmd.Run()
	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		return abort(exitErr)
	}
	return err
}

func abort(e *exec.ExitError) error {
	if ws, ok := e.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return fmt.Errorf("#<Process::Status: pid %d SIG%s (signal %d)>", e.Pid(), sudo.SignalName(ws.Signal()), int(ws.Signal()))
	}
	return fmt.Errorf("Aborted due to non-zero exit status (%d)", e.ExitCode()) //nolint:staticcheck // brew's message, shown to the user
}

// prepareZsh makes zsh skip its new-user wizard where the home is a temporary directory, as brew does.
func prepareZsh(shell string) {
	name, _, _ := strings.Cut(filepath.Base(shell), "-")
	home, err := os.UserHomeDir()
	if name != "zsh" || err != nil {
		return
	}
	temp := os.Getenv("HOMEBREW_TEMP")
	if temp == "" {
		temp = "/private/tmp"
	}
	if resolved, err := filepath.EvalSymlinks(temp); err == nil {
		temp = resolved
	}
	if !strings.HasPrefix(home, temp) {
		return
	}
	_ = os.MkdirAll(home, 0o755)                                                              //fsx:allow the temporary home of the debugging shell, outside the prefix
	if f, err := os.OpenFile(filepath.Join(home, ".zshrc"), os.O_CREATE, 0o644); err == nil { //fsx:allow the temporary home of the debugging shell, outside the prefix
		_ = f.Close()
	}
}
