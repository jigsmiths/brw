package poststep

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func (c *caskFixture) writeAt(path, body string) {
	c.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		c.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		c.t.Fatal(err)
	}
}

func guardStep(condition, base, path string) string {
	return `[{"type":"touch","path":{"path":"{{temp}}/ran"},"guards":[{"condition":"` + condition + `","base":"` + base + `","path":"` + path + `","id":"1"}]}]`
}

func TestSearchPathGuardLooksInEveryDirectoryOfPATH(t *testing.T) {
	c := newCaskFixture(t)
	first, second := t.TempDir(), t.TempDir()
	c.writeAt(filepath.Join(second, "tool-bin"), "#!/bin/sh\n")
	t.Setenv("PATH", first+string(os.PathListSeparator)+second)
	c.mustRun(guardStep("if_exists", "search_path", "tool-bin"))
	if !exists(filepath.Join(c.temp(), "ran")) {
		t.Error("a file in the second directory of PATH was not found")
	}
	c.mustRun(guardStep("unless_exists", "search_path", "tool-bin-missing"))
	c.mustRun(guardStep("if_exists", "search_path", "tool-b*"))
}

func TestSearchPathKeepsAnEmptyEntryAsTheWorkingDirectoryAndDropsTrailingOnes(t *testing.T) {
	c := newCaskFixture(t)
	dir := t.TempDir()
	t.Chdir(dir)
	c.writeAt(filepath.Join(dir, "here"), "")
	t.Setenv("PATH", "/nonexistent::/nonexistent2:")
	c.mustRun(guardStep("if_exists", "search_path", "here"))
	t.Setenv("PATH", "")
	if err := os.Remove(filepath.Join(c.temp(), "ran")); err != nil {
		t.Fatal(err)
	}
	c.mustRun(guardStep("if_exists", "search_path", "here"))
	if exists(filepath.Join(c.temp(), "ran")) {
		t.Error("an empty PATH has no directories to look in")
	}
}

func TestPathBaseIsTheDeprecatedSearchPathAndWarnsOnce(t *testing.T) {
	c := newCaskFixture(t)
	dir := t.TempDir()
	c.writeAt(filepath.Join(dir, "tool-bin"), "")
	t.Setenv("PATH", dir)
	c.mustRun(guardStep("if_exists", "path", "tool-bin"))
	c.mustRun(guardStep("if_exists", "path", "tool-bin"))
	if !exists(filepath.Join(c.temp(), "ran")) {
		t.Error("the path base did not search PATH")
	}
	want := "Warning: Calling `base: :path` in an install steps block is deprecated! Use `base: :search_path` instead.\n"
	if got := c.log.String(); strings.Count(got, want) != 1 {
		t.Errorf("log = %q, want the deprecation once", got)
	}
}

func TestSearchPathBaseIsNotAPlaceToMoveFrom(t *testing.T) {
	c := newCaskFixture(t)
	step := `[{"type":"touch","path":{"base":"search_path","path":"x"}}]`
	if got, want := c.specErr(step), "unknown install step base: search_path"; got != want {
		t.Errorf("error = %q, want %q", got, want)
	}
}

func TestGuardsNeedTheirKeys(t *testing.T) {
	c := newCaskFixture(t)
	if got, want := c.specErr(`[{"type":"touch","path":{"path":"/x"},"guards":[{"id":"1","path":"/"}]}]`), `key not found: "condition"`; got != want {
		t.Errorf("error = %q, want %q", got, want)
	}
	if got, want := c.specErr(`[{"type":"touch","path":{"path":"/x"},"guards":[{"id":"1","condition":"on"}]}]`), `key not found: "value"`; got != want {
		t.Errorf("error = %q, want %q", got, want)
	}
}

func TestCaskBasesFollowBrew(t *testing.T) {
	c := newCaskFixture(t)
	c.mustRun(`[
		{"type":"touch","path":{"base":"formula_opt_prefix","formula":"homebrew/core/dep","path":"t-dep"}},
		{"type":"touch","path":{"base":"formula_pkgetc","formula":"dep","path":"t-etc"}},
		{"type":"touch","path":{"base":"homebrew_prefix","path":"/` + strings.TrimPrefix(filepath.Join(c.prefix, "absolute"), "/") + `"}}
	]`)
	for _, p := range []string{"opt/dep/t-dep", "etc/dep/t-etc", "absolute"} {
		if !c.exists(p) {
			t.Errorf("%s was not made: an absolute path ignores its base", p)
		}
	}
	if got, want := c.specErr(`[{"type":"touch","path":{"base":"formula_opt_prefix","path":"x"}}]`), "missing formula for install step base"; got != want {
		t.Errorf("error = %q, want %q", got, want)
	}
	if got := c.specErr(`[{"type":"touch","path":{"base":"keyboard_layoutdir","path":"/nonexistent-brw-dir/x"}}]`); strings.Contains(got, "unknown install step base") {
		t.Errorf("keyboard_layoutdir is a cask directory: %s", got)
	}
}

func TestCaskTokensThatNeedAFormulaRaise(t *testing.T) {
	c := newCaskFixture(t)
	for _, token := range []string{"prefix", "bin", "opt_prefix", "rack", "pkgshare"} {
		step := `[{"type":"touch","path":{"path":"{{` + token + `}}/x"}}]`
		if got, want := c.specErr(step), "unknown install step base: "+token; got != want {
			t.Errorf("{{%s}}: error = %q, want %q", token, got, want)
		}
	}
	c.mustRun(`[{"type":"touch","path":{"path":"{{caskroom_path}}/a"}},{"type":"touch","path":{"path":"{{bash_completion}}/b"}},
		{"type":"touch","path":{"path":"{{HOMEBREW_PREFIX}}/c-{{unknown_token}}"}}]`)
	for _, p := range []string{"Caskroom/tool/a", "etc/bash_completion.d/b", "c-{{unknown_token}}"} {
		if !c.exists(p) {
			t.Errorf("%s was not made", p)
		}
	}
}

func TestBrewFileAndUserTokens(t *testing.T) {
	c := newCaskFixture(t)
	c.mustRun(`[{"type":"write","content":"{{HOMEBREW_BREW_FILE}} {{user}}","path":{"path":"` + filepath.Join(c.prefix, "out") + `"}}]`)
	if got, want := c.read("out"), filepath.Join(c.prefix, "bin", "brew")+" tester"; got != want {
		t.Errorf("out = %q, want %q", got, want)
	}
	c.ctx.User = ""
	if got, want := c.specErr(`[{"type":"write","overwrite":true,"content":"{{user}}","path":{"path":"`+filepath.Join(c.prefix, "out")+`"}}]`), `key not found: "USER"`; got != want {
		t.Errorf("error = %q, want %q", got, want)
	}
}

func TestCaskStepErrorsCarryNoStepPrefix(t *testing.T) {
	c := newCaskFixture(t)
	err := c.run(`[{"type":"mkdir","path":{"path":"` + c.prefix + `"}}]`)
	if want := "File exists @ dir_s_mkdir - " + c.prefix; err == nil || err.Error() != want {
		t.Errorf("error = %v, want %q", err, want)
	}
}

func TestExpandPathOfAnotherUsersHome(t *testing.T) {
	c := newCaskFixture(t)
	if got, want := c.specErr(`[{"type":"touch","path":{"path":"~nosuchuserbrwxyz/x"}}]`), "user nosuchuserbrwxyz doesn't exist"; got != want {
		t.Errorf("error = %q, want %q", got, want)
	}
}
