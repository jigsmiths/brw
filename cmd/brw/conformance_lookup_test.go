package main

import (
	"strings"
	"testing"
)

func TestConformanceLookupFailures(t *testing.T) {
	e := conformanceEnv(t)
	var cases [][]string
	for _, verb := range []string{"uninstall", "upgrade", "reinstall", "link", "unlink", "pin", "unpin", "deps", "uses", "outdated"} {
		cases = append(cases, []string{verb, "nosuch"}, []string{verb, "homebrew/core/nosuch"})
		if verb != "deps" && verb != "uses" { // brw's deps and uses take one name
			cases = append(cases, []string{verb, "nosuch", "nosuch2"})
		}
	}
	for _, verb := range []string{"uninstall", "upgrade", "reinstall", "outdated"} {
		cases = append(cases, []string{verb, "--formula", "nosuch"}, []string{verb, "--formula", "homebrew/core/nosuch"})
	}
	for _, verb := range []string{"uninstall", "upgrade", "reinstall", "outdated"} {
		cases = append(cases,
			[]string{verb, "--cask", "nosuch"}, []string{verb, "--cask", "nosuch", "nosuch2"},
			[]string{verb, "--cask", "homebrew/cask/nosuch"})
	}
	cases = append(cases,
		[]string{"uninstall", "--force", "nosuch"}, []string{"uninstall", "--force", "--cask", "nosuch"},
		[]string{"deps", "--tree", "nosuch"}, []string{"deps", "--installed", "nosuch"}, []string{"deps", "-1", "nosuch"},
		[]string{"uses", "--installed", "nosuch"}, []string{"uses", "--recursive", "nosuch"},
		[]string{"outdated", "--json", "nosuch"}, []string{"outdated", "--json=v2", "--cask", "nosuch"},
		[]string{"outdated", "--verbose", "nosuch"}, []string{"outdated", "--quiet", "nosuch"},
	)
	for _, args := range cases {
		want := brewRun(t, args...)
		got := brwRun(t, e, args[0], args[1:]...)
		wantErr, gotErr := brwNames(want.stderr), brwNames(got.stderr)
		if args[0] == "uses" {
			// brew's uses also loads every formula and cask, so a broken tap adds unrelated lines.
			wantErr = onlyNosuch(wantErr)
		}
		if want.status != got.status || want.stdout != got.stdout || wantErr != gotErr {
			t.Errorf("%v differs\nbrw:  %d %.300q %.600q\nbrew: %d %.300q %.600q", args,
				got.status, got.stdout, gotErr, want.status, want.stdout, wantErr)
		}
	}
}

func onlyNosuch(s string) string {
	var kept []string
	for _, line := range strings.SplitAfter(s, "\n") {
		if strings.Contains(line, "nosuch") {
			kept = append(kept, line)
		}
	}
	return strings.Join(kept, "")
}
