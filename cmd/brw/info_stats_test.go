package main

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

func TestInfoWithoutNamesPrintsStatistics(t *testing.T) {
	prefix := t.TempDir()
	writeFile(t, filepath.Join(prefix, "Cellar/jq/1.0/bin/jq"), "x")
	writeFile(t, filepath.Join(prefix, "Cellar/age/1.0/bin/age"), "y")
	if err := os.MkdirAll(filepath.Join(prefix, "Cellar/empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	e := &env{host: linux}
	want := regexp.MustCompile(`^2 kegs, 2 files, \d+(\.\d)?[KM]?B\n$`)
	for _, args := range [][]string{{}, {"--formula"}, {"--cask"}, {"--verbose"}} {
		run := runJSON(t, e, "info", append([]string{"-prefix", prefix}, args...)...)
		if run.status != 0 || !want.MatchString(run.stdout) || run.stderr != "" {
			t.Errorf("info %v: status %d, stdout %q, stderr %q", args, run.status, run.stdout, run.stderr)
		}
	}
}

func TestInfoStatisticsCountsOneKeg(t *testing.T) {
	prefix := t.TempDir()
	writeFile(t, filepath.Join(prefix, "Cellar/jq/1.0/bin/jq"), "x")
	got := runJSON(t, &env{host: linux}, "info", "-prefix", prefix)
	if want := regexp.MustCompile(`^1 keg, \d+(\.\d)?[KM]?B\n$`); !want.MatchString(got.stdout) {
		t.Errorf("stdout = %q", got.stdout)
	}
}

func TestInfoStatisticsWithoutCellarPrintsNothing(t *testing.T) {
	got := runJSON(t, &env{host: linux}, "info", "-prefix", t.TempDir())
	if got.status != 0 || got.stdout != "" || got.stderr != "" {
		t.Errorf("status %d, stdout %q, stderr %q", got.status, got.stdout, got.stderr)
	}
}
