package main

import "testing"

func TestConformanceInstallFormulaSwitches(t *testing.T) {
	e := conformanceEnv(t)
	var cases [][]string
	for _, flags := range [][]string{
		{"--cask", "--ignore-dependencies"}, {"--cask", "--only-dependencies"}, {"--cask", "--force-bottle"},
		{"--cask", "--include-test"}, {"--cask", "--skip-post-install"}, {"--cask", "--skip-link"},
		{"--cask", "--overwrite"}, {"--casks", "--skip-link"}, {"--skip-link", "--cask"},
		{"--overwrite", "--skip-link", "--cask"}, {"--cask", "--only-dependencies", "--ignore-dependencies"},
		{"--only-dependencies", "--ignore-dependencies"}, {"--ignore-dependencies", "--only-dependencies"},
		{"--cask", "--as-dependency"}, {"--formula", "--as-dependency"}, {"--as-dependency"},
		{"--ignore-dependencies"}, {"--formula", "--ignore-dependencies"},
		{"--only-dependencies"}, {"--formula", "--skip-link", "--overwrite"},
		{"--skip-post-install", "--include-test", "--force-bottle"},
	} {
		cases = append(cases, append(append([]string{"install", "--dry-run"}, flags...), "zzqqxx"))
		cases = append(cases, append([]string{"install", "--dry-run"}, flags...))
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
