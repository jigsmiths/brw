package poststep

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"

	"github.com/jigsmiths/brw/internal/sudo"
)

const chmodPath = "chmod"

func (r *runner) setPermissions(s step) error {
	var paths []string
	for _, spec := range s.Paths {
		matches, err := r.glob(spec)
		if err != nil {
			return err
		}
		for _, p := range matches {
			if _, err := os.Stat(p); err != nil {
				continue
			}
			paths = append(paths, p)
		}
	}
	if len(paths) == 0 {
		return nil
	}
	args := []string{}
	if !s.NonRecursive {
		args = append(args, "-R")
	}
	args = append(args, "--", s.Permissions)
	args = append(args, paths...)
	_, err := r.commandOutput(chmodPath, args...)
	return err
}

// run has no sandbox: the command gets the user's rights, so it is as trusted as the bottle.
func (r *runner) run(s step) error {
	if s.Command == nil {
		return errors.New("the step has no command")
	}
	var program string
	if s.Command.Base == "" || s.Command.Base == "relative" {
		program = r.expand(s.Command.Path)
	} else {
		var err error
		if program, err = r.resolve(*s.Command); err != nil {
			return err
		}
	}
	args := make([]string, len(s.Args))
	for i, a := range s.Args {
		args[i] = r.expand(a)
	}
	env, err := r.environment(s)
	if err != nil {
		return err
	}
	var dir, input string
	if s.Chdir != nil {
		if dir, err = r.resolve(*s.Chdir); err != nil {
			return err
		}
	}
	if s.StdinPath != nil {
		in, err := r.resolve(*s.StdinPath)
		if err != nil {
			return err
		}
		b, err := os.ReadFile(in)
		if err != nil {
			return rubyErr(err, "rb_sysopen", in)
		}
		input = string(b)
	}
	if s.Sudo == sudoAlways {
		return r.runCommandStep(s, sudo.Command{Exe: program, Args: args, Env: env, Input: input, Dir: dir}, sudo.Sudo)
	}
	return r.runCommandStep(s, sudo.Command{Exe: program, Args: args, Env: env, Input: input, Dir: dir}, sudo.User)
}

var environmentName = regexp.MustCompile(`^[A-Za-z_]\w*$`)

func (r *runner) environment(s step) ([]string, error) {
	var env []string
	for _, k := range slices.Sorted(maps.Keys(s.Env)) {
		if !environmentName.MatchString(k) {
			return nil, fmt.Errorf("Invalid variable name: %s", k) //nolint:staticcheck // brew's message, shown to the user
		}
		env = append(env, k+"="+r.expand(s.Env[k]))
	}
	return env, nil
}

func (r *runner) runCommandStep(s step, c sudo.Command, privilege sudo.Privilege) error {
	c.Privilege, c.MustSucceed = privilege, !s.AllowFailure
	if s.PrintStdout {
		c.Stdout = r.c.Log
	}
	c.Stderr = r.stderr()
	if s.SuppressStderr {
		c.Stderr = io.Discard
	}
	run := r.sudoCommand
	if privilege == sudo.User {
		run = r.userCommand
	}
	res, err := run(c)
	if err != nil || res.Failed {
		return err
	}
	return r.captureStdout(s, res.Stdout)
}

// userCommand runs a step's command as the user, whatever runner the context has for the privileged ones.
func (r *runner) userCommand(c sudo.Command) (sudo.Result, error) {
	c.Secrets = sudo.SensitiveValues()
	return sudo.Exec(r.ctx, c)
}

func (r *runner) stderr() io.Writer {
	return r.c.Err
}

func (r *runner) captureStdout(s step, stdout string) error {
	if s.StdoutPath == nil {
		return nil
	}
	abs, err := r.target(s.StdoutPath)
	if err != nil {
		return err
	}
	if err := r.mkdirAll(filepath.Dir(abs)); err != nil {
		return err
	}
	if err := r.removeAny(abs); err != nil {
		return err
	}
	return r.writeFile(abs, []byte(stdout), fileMode)
}
