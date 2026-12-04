package main

import (
	"regexp"
	"testing"
)

// unlike brew, brw's dry run names each cask's version; that is not what these flags change.
var dryRunVersion = regexp.MustCompile(`(?m)^(0-ad) \S+$`)

func TestConformanceInstallCaskSwitches(t *testing.T) {
	e := conformanceEnv(t)
	var cases [][]string
	for _, flags := range [][]string{
		{"--binaries"}, {"--no-binaries"}, {"--binaries", "--no-binaries"}, {"--require-sha"},
		{"--skip-cask-deps"}, {"--zap"}, {"--language=en,fr"}, {"--language", "ja"},
		{"--no-binaries", "--require-sha", "--skip-cask-deps", "--zap", "--language=fr"},
	} {
		cases = append(cases, append(append([]string{"install", "--dry-run", "--cask"}, flags...), "0-ad"))
	}
	for _, flag := range []string{"--binaries", "--require-sha", "--skip-cask-deps", "--zap", "--language=en"} {
		cases = append(cases, []string{"install", "--dry-run", "--formula", flag, "wget"})
	}
	for _, args := range cases {
		want := brewRun(t, args...)
		got := brwRun(t, e, args[0], args[1:]...)
		wantOut, wantErr := brwNames(want.stdout), brwNames(want.stderr)
		gotOut, gotErr := dryRunVersion.ReplaceAllString(brwNames(got.stdout), "$1"), brwNames(got.stderr)
		if want.status != got.status || wantOut != gotOut || wantErr != gotErr {
			t.Errorf("%v differs\nbrw:  %d %.300q %.300q\nbrew: %d %.300q %.300q", args,
				got.status, gotOut, gotErr, want.status, wantOut, wantErr)
		}
	}
}
