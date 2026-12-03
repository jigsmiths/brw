package main

import (
	"bytes"
	"errors"
	"os"
	osexec "os/exec"
	"strings"
	"testing"
)

func TestConformanceUsageErrors(t *testing.T) {
	e := conformanceEnv(t)
	var cases [][]string
	for _, cmd := range []string{"search", "uses", "pin", "unpin", "link", "unlink", "uninstall", "reinstall", "install", "untap"} {
		cases = append(cases, []string{cmd})
	}
	for _, cmd := range []string{"upgrade", "leaves", "outdated", "list", "info", "deps", "cleanup", "search", "tap",
		"install", "uninstall", "reinstall", "link", "unlink", "pin", "unpin", "uses", "untap"} {
		cases = append(cases, []string{cmd, "--bogus"}, []string{cmd, "-x"})
	}
	cases = append(cases,
		[]string{"list", "--f"}, []string{"list", "--formula=x"}, []string{"install", "--appdir"},
		[]string{"list", "--formula", "--cask", "--x"}, []string{"search", "--desc"},
	)
	for _, args := range cases {
		want := brewFailure(t, args...)
		want.stderr = brwWording(want.stderr)
		got := brwFailure(t, e, args...)
		if got != want {
			t.Errorf("%s differs\nbrw:  %+v\nbrew: %+v", strings.Join(args, " "), clip(got), clip(want))
		}
	}
}

func brewFailure(t *testing.T, args ...string) listRun {
	t.Helper()
	cmd := osexec.Command("brew", args...)
	cmd.Env = append(os.Environ(), "HOMEBREW_NO_AUTO_UPDATE=1", "HOMEBREW_NO_ENV_HINTS=1")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	status := 0
	if exit, ok := errors.AsType[*osexec.ExitError](err); ok {
		status = exit.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return listRun{stdout.String(), stderr.String(), status}
}

func brwFailure(t *testing.T, e *env, args ...string) listRun {
	t.Helper()
	e.err = &bytes.Buffer{}
	out, err := runCmd(t, e, args[0], args[1:]...)
	var stderr bytes.Buffer
	status := exitStatus(&stderr, err)
	return listRun{out, e.err.(*bytes.Buffer).String() + stderr.String(), status}
}
