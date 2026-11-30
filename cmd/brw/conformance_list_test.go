package main

import (
	"bytes"
	"errors"
	"os"
	osexec "os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/jigsmiths/brw/internal/caskroom"
)

type listRun struct {
	stdout, stderr string
	status         int
}

func brewList(t *testing.T, args ...string) listRun {
	t.Helper()
	cmd := osexec.Command("brew", append([]string{"list"}, args...)...)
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

func brwList(t *testing.T, e *env, args ...string) listRun {
	t.Helper()
	e.err = &bytes.Buffer{}
	out, err := runCmd(t, e, "list", args...)
	var stderr bytes.Buffer
	status := exitStatus(&stderr, err)
	msg := strings.ReplaceAll(e.err.(*bytes.Buffer).String()+stderr.String(), "brw tap", "brew tap")
	return listRun{out, msg, status}
}

func TestConformanceListNames(t *testing.T) {
	e := conformanceEnv(t)
	formulae := installedNames(t, e)
	casks, err := caskroom.Installed("/opt/homebrew")
	if err != nil {
		t.Fatal(err)
	}
	var tokens []string
	for _, c := range casks {
		tokens = append(tokens, c.Token)
	}
	if len(formulae) == 0 || len(tokens) == 0 {
		t.Skip("needs an installed formula and cask")
	}
	f, c := formulae[0], tokens[0]

	var cases [][]string
	for _, n := range formulae {
		cases = append(cases, []string{n}, []string{"--formula", n}, []string{"--versions", n}, []string{"--pinned", n}, []string{"--full-name", n})
	}
	racks, _ := os.ReadDir("/opt/homebrew/Cellar")
	for _, r := range racks {
		if r.IsDir() && !slices.Contains(formulae, r.Name()) {
			cases = append(cases, []string{"--versions", r.Name()}, []string{"--pinned", r.Name()}, []string{"--full-name", r.Name()})
		}
	}
	for _, n := range tokens {
		cases = append(cases, []string{n}, []string{"--cask", n}, []string{"--versions", "--cask", n}, []string{"--pinned", "--cask", n}, []string{"--full-name", "--cask", n})
	}
	cases = append(cases,
		append([]string{}, formulae...),
		append([]string{"--versions"}, formulae...),
		append([]string{"--versions", "--formula"}, formulae...),
		append([]string{"--versions", "--cask"}, tokens...),
		append([]string{"--pinned"}, append(append([]string{}, formulae...), tokens...)...),
		append([]string{"--full-name"}, formulae...),
		[]string{f, c}, []string{c, f}, []string{f, f}, []string{"--versions", f, f},
		[]string{strings.ToUpper(f)}, []string{"homebrew/core/" + f}, []string{"homebrew/cask/" + c},
		[]string{"--full-name", "homebrew/core/" + f},
		[]string{"nosuch"}, []string{"nosuch", f}, []string{"--formula", "nosuch"}, []string{"--cask", "nosuch"},
		[]string{"--formula", c}, []string{"--cask", f}, []string{"--cask", c, f}, []string{"--cask", "nosuch", c},
		[]string{"homebrew/core/nosuch"}, []string{"fake/tap/nosuch"}, []string{"--formula", "homebrew/core/nosuch"},
		[]string{"--versions", "nosuch"}, []string{"--versions", c}, []string{"--versions", "--cask", f},
		[]string{"--versions", "--cask", "nosuch", c}, []string{"--versions", "--formula", c, f},
		[]string{"--pinned", "nosuch"}, []string{"--pinned", c}, []string{"--pinned", "--formula", c}, []string{"--pinned", "--cask", f},
		[]string{"--pinned"}, []string{"--pinned", "--versions"}, []string{"--pinned", "--cask"}, []string{"--pinned", "--formula"},
		[]string{"--multiple"}, []string{"--multiple", f}, []string{"--multiple", "--formula"}, []string{"--multiple", "nosuch"},
		[]string{"--full-name"}, []string{"--full-name", "--formula"}, []string{"--full-name", "--cask"},
		[]string{"--full-name", f, c}, []string{"--full-name", "nosuch"}, []string{"--full-name", "--cask", "nosuch"},
		[]string{"--full-name", "--formula", c},
	)
	for _, args := range cases {
		want := brewList(t, args...)
		got := brwList(t, e, args...)
		label := strings.Join(args, " ")
		if len(label) > 80 {
			label = label[:80]
		}
		if got != want {
			t.Errorf("list %s differs\nbrw:  %+v\nbrew: %+v", label, got, want)
		}
	}
}
