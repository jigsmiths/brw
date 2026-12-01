package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/jigsmiths/brw/internal/caskroom"
)

// brew prints the command's usage before a usage error; brw's help text is covered by the help conformance test.
func withoutUsage(stderr string) string {
	if !strings.HasPrefix(stderr, "Usage: ") {
		return stderr
	}
	if _, rest, ok := strings.Cut(stderr, "\nError: "); ok {
		return "Error: " + rest
	}
	return stderr
}

func TestConformanceListOptions(t *testing.T) {
	e := conformanceEnv(t)
	formulae := installedNames(t, e)
	casks, err := caskroom.Installed("/opt/homebrew")
	if err != nil {
		t.Fatal(err)
	}
	if len(formulae) == 0 || len(casks) == 0 {
		t.Skip("needs an installed formula and cask")
	}
	f, c := formulae[0], casks[0].Token

	filters := []string{"--installed-on-request", "--no-installed-on-request", "--poured-from-bottle", "--built-from-source"}
	lsFlags := []string{"-1", "-l", "-r", "-t", "-rt", "-lt", "-lr", "-1r", "-1 -l", "-l -1", "-r -r", "-1 -l -r -t", "-1q", "-1 -q"}
	kinds := []string{"", "--formula", "--formulae", "--cask", "--casks"}

	var cases [][]string
	for _, ls := range lsFlags {
		for _, kind := range kinds {
			cases = append(cases, strings.Fields(ls+" "+kind))
		}
		flags := strings.Fields(ls)
		cases = append(cases, append(slices.Clone(flags), f), append(slices.Clone(flags), "--formula", f),
			append(slices.Clone(flags), "--cask", c), append(slices.Clone(flags), "nosuch"),
			append(slices.Clone(flags), "-q"), append(slices.Clone(flags), "--versions"))
	}
	for _, flag := range filters {
		cases = append(cases, []string{flag}, []string{flag, "--formula"}, []string{flag, "-1"}, []string{flag, "-r"},
			[]string{flag, "-t"}, []string{flag, "-rt"}, []string{flag, "--full-name"}, []string{flag, flag},
			[]string{flag, f}, []string{flag, "--formula", f}, []string{flag, "nosuch"},
			[]string{flag, "--cask"}, []string{flag, "--versions"}, []string{flag, "--multiple"}, []string{flag, "--pinned"},
			[]string{flag, "-l"}, []string{flag, "-1", "--formula"})
		for _, other := range filters {
			cases = append(cases, []string{flag, other}, []string{flag, other, "-r"}, []string{flag, other, "--full-name"})
		}
	}
	cases = append(cases,
		filters,
		append([]string{"-t"}, filters...),
		append([]string{"-r", "--full-name"}, filters...),
		[]string{"--installed-as-dependency"}, []string{"--installed-as-dependency", "--installed-on-request"},
		[]string{"-1", "--versions"}, []string{"--versions", "-1"}, []string{"-l", "--versions"}, []string{"-r", "--multiple"},
		[]string{"-t", "--pinned"}, []string{"-t", "--pinned", "--versions"}, []string{"-1", "--pinned", f},
		[]string{"--full-name", "-l"}, []string{"--full-name", "-r"}, []string{"--full-name", "-t"}, []string{"--full-name", "-1"},
		[]string{"-1", "--full-name", f}, []string{"-1", "--full-name", "--cask"},
		[]string{"--multiple", "--cask"}, []string{"--pinned", "--multiple"}, []string{"--formula", "--cask", "--versions"},
		[]string{"--formula", "--cask", f}, []string{"--multiple", "--cask", "--installed-on-request"},
		[]string{"-x"}, []string{"-1x"}, []string{"-l=3"},
	)
	for _, args := range cases {
		want := brewList(t, args...)
		want.stderr = withoutUsage(want.stderr)
		got := brwList(t, e, args...)
		got.stderr = withoutUsage(got.stderr)
		if got != want {
			t.Errorf("list %s differs\nbrw:  %+v\nbrew: %+v", strings.Join(args, " "), clip(got), clip(want))
		}
	}
}

func clip(r listRun) listRun {
	const limit = 400
	if len(r.stdout) > limit {
		r.stdout = r.stdout[:limit] + "..."
	}
	return r
}
