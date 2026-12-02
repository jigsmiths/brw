package main

import (
	"strings"
	"testing"
)

func TestConformanceUnavailableInstallNames(t *testing.T) {
	e := conformanceEnv(t)
	names := [][]string{
		{"nosuch"}, {"NoSuch"}, {"nosuch", "zzqqxx"}, {"zzqqxx", "nosuch"}, {"nosuch", "nosuch"},
		{"zzqqxx"}, {"firefo"}, {"node@99"}, {"wget2zz"},
		{"homebrew/core/nosuch"}, {"updog"},
	}
	var cases [][]string
	for _, n := range names {
		cases = append(cases, append([]string{"install"}, n...))
		if n[0] == "updog" {
			continue
		}
		for _, flag := range []string{"--formula", "--cask"} {
			if flag == "--cask" && strings.Contains(n[0], "/") { // brew loads it as a path under the core tap
				continue
			}
			cases = append(cases, append([]string{"install", flag}, n...))
		}
	}
	for _, args := range cases {
		want := brewRun(t, args...)
		got := brwRun(t, e, args[0], args[1:]...)
		wantOut, wantErr := brwNames(want.stdout), brwNames(want.stderr)
		gotOut, gotErr := brwNames(got.stdout), brwNames(got.stderr)
		if want.status != got.status || wantOut != gotOut || wantErr != gotErr {
			t.Errorf("%v differs\nbrw:  %d %.400q %.400q\nbrew: %d %.400q %.400q", args,
				got.status, gotOut, gotErr, want.status, wantOut, wantErr)
		}
	}
}

func TestConformanceInfoStatistics(t *testing.T) {
	e := conformanceEnv(t)
	for _, args := range [][]string{{"info"}, {"info", "--formula"}, {"info", "--cask"}, {"info", "--verbose"}} {
		want := brewRun(t, args...)
		got := brwRun(t, e, args[0], args[1:]...)
		if want.status != got.status || want.stdout != got.stdout || want.stderr != got.stderr {
			t.Errorf("%v differs\nbrw:  %d %q %q\nbrew: %d %q %q", args,
				got.status, got.stdout, got.stderr, want.status, want.stdout, want.stderr)
		}
	}
}
