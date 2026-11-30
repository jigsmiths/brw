package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jigsmiths/brw/internal/debrew"
)

const retainedHeading = "==> Temporary files retained at:\n"

func retainedDir(t *testing.T, out string) string {
	t.Helper()
	_, rest, ok := strings.Cut(out, retainedHeading)
	if !ok {
		t.Fatalf("no retained directory in the output:\n%s", out)
	}
	dir, _, _ := strings.Cut(rest, "\n")
	return dir
}

func TestDebugKeepsTheBuildDirectoryOfAFailedBuild(t *testing.T) {
	for name, tt := range map[string]struct {
		args []string
		kept bool
	}{
		"debug":                {[]string{"--debug"}, true},
		"debug short":          {[]string{"-d"}, true},
		"neither":              {nil, false},
		"keep-tmp on failure":  {[]string{"--keep-tmp"}, true},
		"verbose is not debug": {[]string{"--verbose"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			e, prefix, origin, reg := tapBottleStore(t)
			writeTapFormula(t, origin, "tool", strings.Replace(goreleaserTool(t, reg, "1.0"), `bin.install "tool"`, `bin.install "missing"`, 1))
			e.stdin = strings.NewReader("raise\n")
			args := append([]string{"-prefix", prefix}, tt.args...)
			out, err := runCmd(t, e, "install", append(args, "u/t/tool")...)
			if err == nil {
				t.Fatal("a failed build installed")
			}
			if !tt.kept {
				if strings.Contains(out, "Temporary files retained") {
					t.Errorf("output = %q", out)
				}
				return
			}
			dir := retainedDir(t, out)
			if !strings.HasPrefix(filepath.Base(dir), "tool-1.0-") {
				t.Errorf("retained %s, want the build directory of tool 1.0", dir)
			}
			if _, err := os.Stat(filepath.Join(dir, "src")); err != nil {
				t.Errorf("the retained directory has no source: %v", err)
			}
		})
	}
}

func TestKeepTmpKeepsTheBuildDirectoryOfASuccessfulBuild(t *testing.T) {
	e, prefix, origin, reg := tapBottleStore(t)
	writeTapFormula(t, origin, "tool", goreleaserTool(t, reg, "1.0"))
	out, err := runCmd(t, e, "install", "-prefix", prefix, "--keep-tmp", "u/t/tool")
	if err != nil {
		t.Fatalf("%v\n%s", err, e.err)
	}
	if dir := retainedDir(t, out); !exists(t, dir, "src") {
		t.Errorf("%s was not kept", dir)
	}
}

const failingSystemFormula = "class Tool < Formula\n  url \"file:///dev/null\"\n  version \"1.0\"\n" +
	"  sha256 \"e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855\"\n\n" +
	"  def install\n    system \"/usr/bin/false\"\n    (prefix/\"after\").write \"ran\"\n  end\nend\n"

func TestDebugOffersFailuresOfABuildToTheDebrewMenu(t *testing.T) {
	for name, tt := range map[string]struct {
		input    string
		failed   bool
		wantMenu bool
		kept     bool
		env      string
	}{
		"ignore resumes after the failure": {input: "ignore\n", wantMenu: true},
		"raise fails the build":            {input: "raise\n", failed: true, wantMenu: true, kept: true},
		"the end of input exits":           {input: "", failed: true, wantMenu: true},
		"disabled":                         {input: "ignore\n", failed: true, env: "1", kept: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("HOMEBREW_DISABLE_DEBREW", tt.env)
			e, prefix, origin, _ := tapBottleStore(t)
			writeTapFormula(t, origin, "tool", failingSystemFormula)
			e.stdin = strings.NewReader(tt.input)
			out, err := runCmd(t, e, "install", "-prefix", prefix, "--debug", "u/t/tool")
			if (err != nil) != tt.failed {
				t.Fatalf("err = %v\n%s\n%s", err, out, e.err)
			}
			if got := strings.Contains(out, "Choose an action: "); got != tt.wantMenu {
				t.Errorf("menu shown = %v, want %v:\n%s", got, tt.wantMenu, out)
			}
			if tt.wantMenu && !strings.Contains(out, "BuildError: failed executing: /usr/bin/false") {
				t.Errorf("the menu did not say what was raised:\n%s", out)
			}
			if got := strings.Contains(out, retainedHeading); got != tt.kept {
				t.Errorf("build directory kept = %v, want %v: leaving through Kernel#exit is not a StandardError, so brew keeps nothing:\n%s", got, tt.kept, out)
			}
			after := exists(t, prefix, "Cellar/tool/1.0/after")
			if after == tt.failed {
				t.Errorf("the statement after the failure ran = %v, failed = %v", after, tt.failed)
			}
		})
	}
}

func TestTheEndOfInputInTheDebrewMenuExitsWithStatusZero(t *testing.T) {
	var stderr strings.Builder
	if code := exitStatus(&stderr, debrew.ExitError{}); code != 0 || stderr.Len() != 0 {
		t.Errorf("code %d, stderr %q", code, stderr.String())
	}
}
