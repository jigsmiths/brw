package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func (s *store) edit(token string, change func(c map[string]any)) {
	s.t.Helper()
	for _, c := range s.casks {
		if c["token"] == token {
			change(c)
			return
		}
	}
	s.t.Fatalf("no cask %s", token)
}

func installApp(t *testing.T, s *store, args ...string) (out string, e *env, prefix string, err error) {
	t.Helper()
	t.Setenv("HOMEBREW_CASK_OPTS", "")
	e, prefix = s.env()
	full := append([]string{"-prefix", prefix, "--appdir", t.TempDir(), "--cask"}, args...)
	out, err = runCmd(t, e, "install", append(full, "app")...)
	return out, e, prefix, err
}

func TestInstallAcceptsBrewsCaskSwitches(t *testing.T) {
	for _, flag := range []string{"--binaries", "--no-binaries", "--require-sha", "--skip-cask-deps", "--zap", "--language=en,fr"} {
		t.Run(flag, func(t *testing.T) {
			s := newStore(t)
			s.appCask("app")
			out, e, prefix, err := installApp(t, s, flag)
			if err != nil {
				t.Fatalf("%v\n%s\n%s", err, out, e.err)
			}
			if !exists(t, prefix, "Caskroom/app/1.0") {
				t.Error("the cask should be installed")
			}
		})
	}
}

func TestInstallLinksBinariesUnlessTold(t *testing.T) {
	for _, tt := range []struct {
		args []string
		want bool
	}{
		{nil, true},
		{[]string{"--binaries"}, true},
		{[]string{"--no-binaries"}, false},
		{[]string{"--binaries", "--no-binaries"}, false},
		{[]string{"--no-binaries", "--binaries"}, true},
	} {
		s := newStore(t)
		s.appCask("app")
		out, e, prefix, err := installApp(t, s, tt.args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s\n%s", tt.args, err, out, e.err)
		}
		if got := exists(t, prefix, "bin/tool"); got != tt.want {
			t.Errorf("%v: binary linked = %v, want %v", tt.args, got, tt.want)
		}
	}
}

func TestInstallHonoursCaskOptsForBinaries(t *testing.T) {
	s := newStore(t)
	s.appCask("app")
	e, prefix := s.env()
	t.Setenv("HOMEBREW_CASK_OPTS", "--no-binaries")
	if out, err := runCmd(t, e, "install", "-prefix", prefix, "--appdir", t.TempDir(), "--cask", "app"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if exists(t, prefix, "bin/tool") {
		t.Error("HOMEBREW_CASK_OPTS=--no-binaries should skip the link")
	}
}

func TestInstallRequireShaRefusesACaskWithoutOne(t *testing.T) {
	for _, tt := range []struct {
		args []string
		opts string
	}{{[]string{"--require-sha"}, ""}, {nil, "--require-sha"}} {
		s := newStore(t)
		s.appCask("app")
		s.edit("app", func(c map[string]any) { c["sha256"] = "no_check" })
		e, prefix := s.env()
		t.Setenv("HOMEBREW_CASK_OPTS", tt.opts)
		args := append([]string{"-prefix", prefix, "--appdir", t.TempDir(), "--cask"}, tt.args...)
		_, err := runCmd(t, e, "install", append(args, "app")...)
		want := "Cask 'app' does not have a sha256 checksum defined.\nThis means you have the --require-sha option set, perhaps in your `$HOMEBREW_CASK_OPTS`."
		if err == nil || !strings.Contains(err.Error()+e.err.(*bytes.Buffer).String(), want) {
			t.Errorf("%v %q: err = %v, stderr = %q", tt.args, tt.opts, err, e.err)
		}
		if exists(t, prefix, "Caskroom/app") {
			t.Errorf("%v %q: nothing should be installed", tt.args, tt.opts)
		}
	}
}

func TestInstallWithoutRequireShaAcceptsNoCheck(t *testing.T) {
	s := newStore(t)
	s.appCask("app")
	s.edit("app", func(c map[string]any) { c["sha256"] = "no_check" })
	out, e, prefix, err := installApp(t, s)
	if err != nil || !exists(t, prefix, "Caskroom/app/1.0") {
		t.Fatalf("%v\n%s\n%s", err, out, e.err)
	}
}

func TestInstallSkipCaskDepsSkipsCaskDependenciesOnly(t *testing.T) {
	s := newStore(t)
	s.formula(jqBottle(), nil, nil)
	s.appCask("dep")
	s.retarget("dep")
	s.appCask("app")
	s.dependsOn("app", []string{"jq"}, []string{"dep"})
	out, e, prefix, err := installApp(t, s, "--skip-cask-deps")
	if err != nil {
		t.Fatalf("%v\n%s\n%s", err, out, e.err)
	}
	if exists(t, prefix, "Caskroom/dep") {
		t.Error("the dependency cask should be skipped")
	}
	if !exists(t, prefix, "Cellar/jq/1.0") || !exists(t, prefix, "Caskroom/app/1.0") {
		t.Error("the formula dependency and the cask should be installed")
	}
	if !strings.Contains(out, "==> Installing dependencies: jq, dep\n") {
		t.Errorf("stdout:\n%s", out)
	}
	if want := "Warning: `--skip-cask-deps` is set; skipping installation of dep.\n"; !strings.Contains(e.err.(*bytes.Buffer).String(), want) {
		t.Errorf("stderr = %q, want it to contain %q", e.err, want)
	}
}

func TestInstallDryRunSkipCaskDepsHidesCaskDependencies(t *testing.T) {
	s := newStore(t)
	s.formula(jqBottle(), nil, nil)
	s.appCask("dep")
	s.appCask("app")
	s.dependsOn("app", []string{"jq"}, []string{"dep"})
	out, e, _, err := installApp(t, s, "--dry-run", "--skip-cask-deps")
	if err != nil {
		t.Fatalf("%v\n%s\n%s", err, out, e.err)
	}
	if want := "==> Would install 1 dependency for app:\njq\n"; !strings.Contains(out, want) {
		t.Errorf("stdout = %q, want it to contain %q", out, want)
	}
}

func TestInstallRejectsCaskSwitchesWithFormula(t *testing.T) {
	for _, flag := range []string{"--binaries", "--require-sha", "--skip-cask-deps", "--zap", "--language=en"} {
		s := newStore(t)
		e, prefix := s.env()
		_, err := runCmd(t, e, "install", "-prefix", prefix, "--formula", flag, "jq")
		name, _, _ := strings.Cut(flag, "=")
		if want := "Invalid usage: Options --formula and " + name + " are mutually exclusive."; err == nil || err.Error() != want {
			t.Errorf("%s: err = %v, want %s", flag, err, want)
		}
	}
}

func TestInstallFormulaAcceptsNoBinaries(t *testing.T) {
	s := newStore(t)
	s.formula(jqBottle(), nil, nil)
	e, prefix := s.env()
	if out, err := runCmd(t, e, "install", "-prefix", prefix, "--formula", "--no-binaries", "jq"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

func localised(s *store) {
	s.appCask("japanese")
	japanese := s.casks[0]
	s.casks = nil
	s.appCask("app")
	s.edit("app", func(c map[string]any) {
		c["languages"] = []string{"en", "ja"}
		c["language_variations"] = []any{
			map[string]any{"languages": []string{"en"}, "default": true, "value": "en-US"},
			map[string]any{"languages": []string{"ja"}, "default": false, "value": "ja-JP", "version": "2.0",
				"url": japanese["url"], "sha256": japanese["sha256"]},
		}
	})
}

func TestInstallLanguagePicksTheFirstMatchingVariation(t *testing.T) {
	for _, tt := range []struct{ flag, version string }{
		{"--language=ja", "2.0"},
		{"--language=fr,ja", "2.0"},
		{"--language=en,ja", "1.0"},
		{"--language=en", "1.0"},
	} {
		s := newStore(t)
		localised(s)
		out, e, prefix, err := installApp(t, s, tt.flag)
		if err != nil {
			t.Fatalf("%s: %v\n%s\n%s", tt.flag, err, out, e.err)
		}
		if !exists(t, prefix, "Caskroom/app/"+tt.version) {
			t.Errorf("%s: want Caskroom/app/%s", tt.flag, tt.version)
		}
	}
}

func TestInstallRecordsTheLanguagesInTheCaskConfig(t *testing.T) {
	s := newStore(t)
	s.appCask("app")
	e, prefix := s.env()
	t.Setenv("HOMEBREW_CASK_OPTS", "")
	apps := t.TempDir()
	if out, err := runCmd(t, e, "install", "-prefix", prefix, "--appdir", apps, "--language=en,fr", "--cask", "app"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	b, err := os.ReadFile(filepath.Join(prefix, "Caskroom/app/.metadata/config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if want := `"explicit":{"appdir":"` + apps + `","languages":["en","fr"]}`; !strings.Contains(string(b), want) {
		t.Errorf("config.json = %s, want it to contain %s", b, want)
	}
}
