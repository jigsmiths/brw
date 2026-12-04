package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jigsmiths/brw/internal/caskroom"
	"github.com/jigsmiths/brw/internal/cellar"
	"github.com/jigsmiths/brw/internal/install/installtest"
)

func appWithLib(s *store) {
	s.formula(installtest.Bottle{Name: "libx", Version: "2.0", Files: []installtest.File{file("lib/libx.a", "x", 0)}}, nil, nil)
	s.formula(installtest.Bottle{Name: "app", Version: "1.0", Files: []installtest.File{file("bin/app", "#!/bin/sh\n", 0o755)}, Deps: []string{"libx"}}, []string{"libx"}, nil)
}

func receiptOf(t *testing.T, prefix, name string) *cellar.Receipt {
	t.Helper()
	kegs, err := cellar.Prefix(prefix).Kegs()
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range kegs {
		if k.Name == name {
			return k.Receipt
		}
	}
	t.Fatalf("%s is not installed", name)
	return nil
}

func TestInstallAsDependencyLeavesFormulaOffRequest(t *testing.T) {
	s := newStore(t)
	appWithLib(s)
	e, prefix := s.env()
	if out, err := runCmd(t, e, "install", "--as-dependency", "-prefix", prefix, "app"); err != nil {
		t.Fatalf("%v\n%s\n%s", err, out, stderrOf(e))
	}
	for _, name := range []string{"app", "libx"} {
		if receiptOf(t, prefix, name).InstalledOnRequest {
			t.Errorf("%s should not be on request", name)
		}
	}
}

func TestInstallAsDependencyLeavesCaskOffRequest(t *testing.T) {
	s := newStore(t)
	s.appCask("app")
	_, e, prefix, err := installApp(t, s, "--as-dependency")
	if err != nil {
		t.Fatalf("%v\n%s", err, stderrOf(e))
	}
	installed, err := caskroom.Installed(prefix)
	if err != nil || len(installed) != 1 {
		t.Fatalf("installed = %v, %v", installed, err)
	}
	if installed[0].OnRequest {
		t.Error("the cask should not be on request")
	}
}

func TestInstallAsDependencyStillWarnsAboutInstalledFormulae(t *testing.T) {
	s := newStore(t)
	appWithLib(s)
	e, prefix := s.env()
	if _, err := runCmd(t, e, "install", "-prefix", prefix, "app"); err != nil {
		t.Fatal(err)
	}
	if _, err := runCmd(t, e, "install", "--as-dependency", "-prefix", prefix, "app"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stderrOf(e), "app is already installed") {
		t.Errorf("stderr = %q", stderrOf(e))
	}
	if !receiptOf(t, prefix, "app").InstalledOnRequest {
		t.Error("a package that was requested keeps its status")
	}
}

func TestInstallOnlyDependenciesSkipsTheNamedFormula(t *testing.T) {
	s := newStore(t)
	appWithLib(s)
	e, prefix := s.env()
	out, err := runCmd(t, e, "install", "--only-dependencies", "-prefix", prefix, "app")
	if err != nil {
		t.Fatalf("%v\n%s\n%s", err, out, stderrOf(e))
	}
	if !exists(t, prefix, "Cellar/libx/2.0") || exists(t, prefix, "Cellar/app") {
		t.Error("only the dependency should be installed")
	}
	if receiptOf(t, prefix, "libx").InstalledOnRequest {
		t.Error("a dependency is not on request")
	}
}

func TestInstallOnlyDependenciesSaysWhenThereIsNothingToInstall(t *testing.T) {
	s := newStore(t)
	appWithLib(s)
	e, prefix := s.env()
	if _, err := runCmd(t, e, "install", "-prefix", prefix, "libx"); err != nil {
		t.Fatal(err)
	}
	e.err = &bytes.Buffer{}
	out, err := runCmd(t, e, "install", "--only-dependencies", "-prefix", prefix, "app")
	if err != nil {
		t.Fatal(err)
	}
	if out != "All dependencies for app are satisfied.\n" || stderrOf(e) != "" {
		t.Errorf("stdout = %q, stderr = %q", out, stderrOf(e))
	}
}

func TestInstallOnlyDependenciesInstallsDependenciesOfAnInstalledFormula(t *testing.T) {
	s := newStore(t)
	appWithLib(s)
	e, prefix := s.env()
	if _, err := runCmd(t, e, "install", "--ignore-dependencies", "-prefix", prefix, "app"); err != nil {
		t.Fatal(err)
	}
	e.err = &bytes.Buffer{}
	if out, err := runCmd(t, e, "install", "--only-dependencies", "-prefix", prefix, "app"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !exists(t, prefix, "Cellar/libx/2.0") {
		t.Error("the missing dependency should be installed")
	}
	if stderrOf(e) != "" {
		t.Errorf("stderr = %q, want no already installed warning", stderrOf(e))
	}
}

func TestInstallOnlyDependenciesDryRunLeavesOutTheFormula(t *testing.T) {
	s := newStore(t)
	appWithLib(s)
	e, prefix := s.env()
	out, err := runCmd(t, e, "install", "--only-dependencies", "--dry-run", "-prefix", prefix, "app")
	if want := "==> Would install 1 formula:\nlibx 2.0\n"; err != nil || out != want {
		t.Errorf("output = %q, %v, want %q", out, err, want)
	}
}

func TestInstallIgnoreDependenciesPlansOnlyTheNamedFormula(t *testing.T) {
	s := newStore(t)
	appWithLib(s)
	e, prefix := s.env()
	out, err := runCmd(t, e, "install", "--ignore-dependencies", "-prefix", prefix, "app")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if exists(t, prefix, "Cellar/libx") || !exists(t, prefix, "Cellar/app/1.0") {
		t.Error("only the named formula should be installed")
	}
	if deps := receiptOf(t, prefix, "app").RuntimeDependencies; len(deps) != 1 || deps[0].FullName != "libx" {
		t.Errorf("runtime dependencies = %v, want the receipt to still name libx", deps)
	}
	want := "Warning: `--ignore-dependencies` is an unsupported brw developer option!\n" +
		"Adjust your PATH to put any preferred versions of applications earlier in the\n" +
		"PATH rather than using this unsupported option!\n\n"
	if stderrOf(e) != want {
		t.Errorf("stderr = %q, want %q", stderrOf(e), want)
	}
}

func TestInstallIgnoreDependenciesDryRun(t *testing.T) {
	s := newStore(t)
	appWithLib(s)
	e, prefix := s.env()
	out, err := runCmd(t, e, "install", "--ignore-dependencies", "--dry-run", "-prefix", prefix, "app")
	if want := "==> Would install 1 formula:\napp 1.0\n"; err != nil || out != want {
		t.Errorf("output = %q, %v, want %q", out, err, want)
	}
}

func TestInstallIncludeTestAddsTestDependenciesOfNamedFormulae(t *testing.T) {
	for _, include := range []bool{false, true} {
		s := newStore(t)
		s.formula(installtest.Bottle{Name: "libt", Version: "3.0", Files: []installtest.File{file("lib/libt.a", "t", 0)}}, nil, nil)
		s.formula(installtest.Bottle{Name: "app", Version: "1.0", Files: []installtest.File{file("bin/app", "#!/bin/sh\n", 0o755)}}, nil,
			map[string]any{"test_dependencies": []string{"libt"}})
		e, prefix := s.env()
		args := []string{"-prefix", prefix}
		if include {
			args = append(args, "--include-test")
		}
		if out, err := runCmd(t, e, "install", append(args, "app")...); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		if got := exists(t, prefix, "Cellar/libt/3.0"); got != include {
			t.Errorf("--include-test=%v: libt installed = %v", include, got)
		}
		if include && receiptOf(t, prefix, "libt").InstalledOnRequest {
			t.Error("a test dependency is not on request")
		}
		if deps := receiptOf(t, prefix, "app").RuntimeDependencies; len(deps) != 0 {
			t.Errorf("runtime dependencies = %v, want none", deps)
		}
	}
}

func TestInstallSkipLinkInstallsWithoutLinking(t *testing.T) {
	s := newStore(t)
	s.formula(jqBottle(), nil, nil)
	e, prefix := s.env()
	out, err := runCmd(t, e, "install", "--skip-link", "-prefix", prefix, "jq")
	if err != nil {
		t.Fatalf("%v\n%s\n%s", err, out, stderrOf(e))
	}
	if !exists(t, prefix, "Cellar/jq/1.0/bin/jq") || !exists(t, prefix, "opt/jq") {
		t.Error("the keg and its opt link should exist")
	}
	if exists(t, prefix, "bin/jq") || exists(t, prefix, "var/homebrew/linked/jq") {
		t.Error("nothing should be linked into the prefix")
	}
	if want := "==> Skipping 'link' on request\nYou can run it manually using:\n  brw link jq\n"; !strings.Contains(out, want) {
		t.Errorf("stdout = %q, want it to contain %q", out, want)
	}
	if strings.Contains(out, "keg-only") {
		t.Errorf("a skipped link is not a keg-only notice: %q", out)
	}
	if !receiptOf(t, prefix, "jq").InstalledOnRequest {
		t.Error("the named formula stays on request")
	}
}

func TestInstallSkipLinkAppliesToTheNamedFormulaOnly(t *testing.T) {
	s := newStore(t)
	appWithLib(s)
	e, prefix := s.env()
	if out, err := runCmd(t, e, "install", "--skip-link", "-prefix", prefix, "app"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !exists(t, prefix, "lib/libx.a") || exists(t, prefix, "bin/app") {
		t.Error("the dependency should be linked and the named formula not")
	}
}

func TestInstallSkipLinkIgnoresLinkedConflicts(t *testing.T) {
	for _, skip := range []bool{false, true} {
		s := newStore(t)
		s.formula(installtest.Bottle{Name: "other", Version: "1.0", Files: []installtest.File{file("bin/other", "#!/bin/sh\n", 0o755)}}, nil, nil)
		s.formula(installtest.Bottle{Name: "app", Version: "1.0", Files: []installtest.File{file("bin/app", "#!/bin/sh\n", 0o755)}}, nil,
			map[string]any{"conflicts_with": []string{"other"}, "conflicts_with_reasons": []string{""}})
		e, prefix := s.env()
		if _, err := runCmd(t, e, "install", "-prefix", prefix, "other"); err != nil {
			t.Fatal(err)
		}
		args := []string{"-prefix", prefix}
		if skip {
			args = append(args, "--skip-link")
		}
		_, err := runCmd(t, e, "install", append(args, "app")...)
		if (err == nil) != skip {
			t.Errorf("--skip-link=%v: err = %v", skip, err)
		}
	}
}

func TestInstallSkipPostInstallSaysSo(t *testing.T) {
	s := newStore(t)
	s.formula(installtest.Bottle{Name: "ok", Version: "1.0", Files: []installtest.File{file("bin/ok", "o", 0o755)}}, nil,
		map[string]any{"post_install_steps": []any{map[string]any{"type": "mkdir_p", "path": map[string]any{"base": "var", "path": "lib/ok"}}}})
	e, prefix := s.env()
	out, err := runCmd(t, e, "install", "--skip-post-install", "-prefix", prefix, "ok")
	if err != nil {
		t.Fatalf("%v\n%s\n%s", err, out, stderrOf(e))
	}
	if exists(t, prefix, "var/lib/ok") {
		t.Error("post_install should not run")
	}
	if want := "==> Skipping 'post_install' on request\nYou can run it manually using:\n  brw postinstall ok\n"; !strings.Contains(out, want) {
		t.Errorf("stdout = %q, want it to contain %q", out, want)
	}
	if strings.Contains(out, "Running post_install") {
		t.Errorf("stdout = %q", out)
	}
}

func TestInstallQuietHidesTheSkipNotices(t *testing.T) {
	s := newStore(t)
	s.formula(jqBottle(), nil, nil)
	e, prefix := s.env()
	out, err := runCmd(t, e, "install", "-q", "--skip-link", "--skip-post-install", "-prefix", prefix, "jq")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "Skipping") {
		t.Errorf("stdout = %q", out)
	}
}

func TestInstallOverwriteReplacesFilesInTheWay(t *testing.T) {
	s := newStore(t)
	s.formula(jqBottle(), nil, nil)
	e, prefix := s.env()
	if err := os.MkdirAll(filepath.Join(prefix, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(prefix, "bin/jq"), []byte("mine"), 0o755); err != nil {
		t.Fatal(err)
	}
	out, err := runCmd(t, e, "install", "--overwrite", "-prefix", prefix, "jq")
	if err != nil {
		t.Fatalf("%v\n%s\n%s", err, out, stderrOf(e))
	}
	target, err := os.Readlink(filepath.Join(prefix, "bin/jq"))
	if err != nil || !strings.HasSuffix(target, "Cellar/jq/1.0/bin/jq") {
		t.Errorf("bin/jq -> %q, %v", target, err)
	}
}

func TestInstallForceBottleUsesABottleBuiltForAnotherPrefix(t *testing.T) {
	for _, force := range []bool{false, true} {
		s := newStore(t)
		s.formula(jqBottle(), nil, nil)
		s.setBottle("jq", func(file map[string]any) { file["cellar"] = "/nowhere/Cellar" })
		e, prefix := s.env()
		args := []string{"-prefix", prefix}
		if force {
			args = append(args, "--force-bottle")
		}
		out, err := runCmd(t, e, "install", append(args, "jq")...)
		if got := exists(t, prefix, "Cellar/jq/1.0"); got != force {
			t.Errorf("--force-bottle=%v: installed = %v, err = %v\n%s\n%s", force, got, err, out, stderrOf(e))
		}
	}
}

func TestInstallForceBottleNeedsABottle(t *testing.T) {
	s := newStore(t)
	s.formula(jqBottle(), nil, nil)
	s.setBottle("jq", func(file map[string]any) { file["cellar"] = "/nowhere/Cellar" })
	s.moveBottleTag("jq", "arm64_tahoe", "x86_64_linux")
	e, prefix := s.env()
	_, err := runCmd(t, e, "install", "--force-bottle", "-prefix", prefix, "jq")
	if err == nil {
		t.Fatal("want an error")
	}
	if want := "Error: `--force-bottle` passed but jq has no bottle!\n"; !strings.Contains(stderrOf(e), want) {
		t.Errorf("stderr = %q, want it to contain %q", stderrOf(e), want)
	}
}

func TestInstallFormulaSwitchesConflictLikeBrew(t *testing.T) {
	prefixed := func(prefix string, args ...string) []string { return append([]string{"-prefix", prefix}, args...) }
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"--cask", "--ignore-dependencies"}, "Options --cask and --ignore-dependencies are mutually exclusive."},
		{[]string{"--cask", "--only-dependencies"}, "Options --cask and --only-dependencies are mutually exclusive."},
		{[]string{"--cask", "--force-bottle"}, "Options --cask and --force-bottle are mutually exclusive."},
		{[]string{"--cask", "--include-test"}, "Options --cask and --include-test are mutually exclusive."},
		{[]string{"--cask", "--skip-post-install"}, "Options --cask and --skip-post-install are mutually exclusive."},
		{[]string{"--cask", "--skip-link"}, "Options --cask and --skip-link are mutually exclusive."},
		{[]string{"--cask", "--overwrite"}, "Options --cask and --overwrite are mutually exclusive."},
		{[]string{"--casks", "--skip-link"}, "Options --cask and --skip-link are mutually exclusive."},
		{[]string{"--overwrite", "--skip-link", "--cask"}, "Options --cask and --skip-link are mutually exclusive."},
		{[]string{"--cask", "--only-dependencies", "--ignore-dependencies"}, "Options --cask and --ignore-dependencies are mutually exclusive."},
		{[]string{"--only-dependencies", "--ignore-dependencies"}, "Options --ignore-dependencies and --only-dependencies are mutually exclusive."},
		{[]string{"--ignore-dependencies", "--only-dependencies"}, "Options --ignore-dependencies and --only-dependencies are mutually exclusive."},
	} {
		for _, names := range [][]string{{"jq"}, nil} {
			s := newStore(t)
			s.formula(jqBottle(), nil, nil)
			e, prefix := s.env()
			_, err := runCmd(t, e, "install", append(prefixed(prefix, tt.args...), names...)...)
			if _, ok := errors.AsType[helpUsage](err); !ok || err.Error() != "Invalid usage: "+tt.want {
				t.Errorf("%v %v: err = %v (%T), want usage error %q", tt.args, names, err, err, tt.want)
			}
		}
	}
}

func TestInstallFormulaSwitchesAreAcceptedWithFormulaOrNoKind(t *testing.T) {
	for _, flag := range []string{"--as-dependency", "--formula --as-dependency", "--formula --skip-link", "--formula --force-bottle"} {
		s := newStore(t)
		s.formula(jqBottle(), nil, nil)
		e, prefix := s.env()
		args := append([]string{"-prefix", prefix}, strings.Fields(flag)...)
		if out, err := runCmd(t, e, "install", append(args, "jq")...); err != nil {
			t.Errorf("%s: %v\n%s", flag, err, out)
		}
	}
}

func (s *store) bottleFiles(name string) map[string]any {
	s.t.Helper()
	for _, f := range s.formulae {
		if f["name"] == name {
			return f["bottle"].(map[string]any)["stable"].(map[string]any)["files"].(map[string]any)
		}
	}
	s.t.Fatalf("no formula %s", name)
	return nil
}

func (s *store) setBottle(name string, change func(file map[string]any)) {
	for _, file := range s.bottleFiles(name) {
		change(file.(map[string]any))
	}
}

func (s *store) moveBottleTag(name, from, to string) {
	files := s.bottleFiles(name)
	files[to] = files[from]
	delete(files, from)
}
