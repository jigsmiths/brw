package main

import (
	"strings"
	"testing"
)

const (
	didYouMeanJq  = "Error: No available formula with the name \"jqq\". Did you mean jq?\n"
	caskNoSuchOne = "Error: Cask 'nosuchone' is unavailable: No Cask with this name exists.\n"
	formulaNoOne  = "Error: No available formula with the name \"nosuchone\".\n"
	formulaNoTwo  = "Error: No available formula with the name \"nosuchtwo\".\n"
	orCaskQual    = "Error: No available formula or cask with the name \"homebrew/core/nosuchone\".\n"
)

func lookupEnv(t *testing.T) (*env, string) {
	t.Helper()
	return &env{host: mac, client: apiServer(t)}, listPrefix(t)
}

func TestLookupFailuresMatchBrew(t *testing.T) {
	for _, tt := range []struct {
		name   string
		cmd    string
		args   []string
		stderr string
		status int
	}{
		{"uninstall", "uninstall", []string{"jqq"}, didYouMeanJq, 1},
		{"upgrade", "upgrade", []string{"jqq"}, didYouMeanJq, 1},
		{"reinstall", "reinstall", []string{"jqq"}, didYouMeanJq, 1},
		{"link", "link", []string{"jqq"}, didYouMeanJq, 1},
		{"unlink", "unlink", []string{"jqq"}, didYouMeanJq, 1},
		{"pin", "pin", []string{"jqq"}, didYouMeanJq, 1},
		{"unpin", "unpin", []string{"jqq"}, didYouMeanJq, 1},
		{"deps", "deps", []string{"jqq"}, didYouMeanJq, 1},
		{"deps tree", "deps", []string{"--tree", "jqq"}, didYouMeanJq, 1},
		{"deps installed", "deps", []string{"--installed", "jqq"}, didYouMeanJq, 1},
		{"outdated", "outdated", []string{"jqq"}, didYouMeanJq, 1},
		{"uses is a warning", "uses", []string{"jqq"}, "Warning: No available formula with the name \"jqq\". Did you mean jq?\n", 0},
		{"uses installed", "uses", []string{"--installed", "jqq"}, "Warning: No available formula with the name \"jqq\". Did you mean jq?\n", 0},

		{"uninstall tap name", "uninstall", []string{"homebrew/core/nosuchone"}, orCaskQual, 1},
		{"upgrade tap name", "upgrade", []string{"homebrew/core/nosuchone"}, orCaskQual, 1},
		{"reinstall tap name", "reinstall", []string{"homebrew/core/nosuchone"}, orCaskQual, 1},
		{"link tap name", "link", []string{"homebrew/core/nosuchone"}, orCaskQual, 1},
		{"pin tap name", "pin", []string{"homebrew/core/nosuchone"}, orCaskQual, 1},
		{"deps tap name", "deps", []string{"homebrew/core/nosuchone"}, orCaskQual, 1},
		{"outdated tap name", "outdated", []string{"homebrew/core/nosuchone"}, orCaskQual, 1},
		{"uses tap name", "uses", []string{"homebrew/core/nosuchone"}, "Warning: No available formula with the name \"homebrew/core/nosuchone\".\n", 0},
		{"uninstall --formula tap name", "uninstall", []string{"--formula", "homebrew/core/nosuchone"}, "Error: No available formula with the name \"homebrew/core/nosuchone\".\n", 1},
		{"outdated --formula tap name", "outdated", []string{"--formula", "homebrew/core/nosuchone"}, "Error: No available formula with the name \"homebrew/core/nosuchone\".\n", 1},

		{"uninstall reports every name", "uninstall", []string{"nosuchone", "nosuchtwo"}, formulaNoOne + formulaNoTwo, 1},
		{"upgrade reports every name", "upgrade", []string{"nosuchone", "nosuchtwo"}, formulaNoOne + formulaNoTwo, 1},
		{"reinstall reports every name", "reinstall", []string{"nosuchone", "nosuchtwo"}, formulaNoOne + formulaNoTwo, 1},
		{"link stops at the first", "link", []string{"nosuchone", "nosuchtwo"}, formulaNoOne, 1},
		{"unlink stops at the first", "unlink", []string{"nosuchone", "nosuchtwo"}, formulaNoOne, 1},
		{"pin stops at the first", "pin", []string{"nosuchone", "nosuchtwo"}, formulaNoOne, 1},
		{"unpin stops at the first", "unpin", []string{"nosuchone", "nosuchtwo"}, formulaNoOne, 1},
		{"outdated stops at the first", "outdated", []string{"nosuchone", "nosuchtwo"}, formulaNoOne, 1},

		{"uninstall --cask", "uninstall", []string{"--cask", "nosuchone", "nosuchtwo"}, caskNoSuchOne, 1},
		{"uninstall --force --cask", "uninstall", []string{"--force", "--cask", "nosuchone"}, caskNoSuchOne, 1},
		{"upgrade --cask", "upgrade", []string{"--cask", "nosuchone", "nosuchtwo"}, caskNoSuchOne, 1},
		{"reinstall --cask", "reinstall", []string{"--cask", "nosuchone", "nosuchtwo"}, caskNoSuchOne, 1},
		{"outdated --cask", "outdated", []string{"--cask", "nosuchone", "nosuchtwo"}, caskNoSuchOne, 1},
		{"uninstall --cask tap name", "uninstall", []string{"--cask", "homebrew/cask/nosuchone"}, "Error: Cask 'homebrew/cask/nosuchone' is unavailable.\nThis command requires the tap homebrew/cask.\nIf you trust this tap, tap it explicitly and then try again:\n  brw tap homebrew/cask\n", 1},
		{"uninstall --formula names the keg", "uninstall", []string{"--formula", "nosuchone"}, "Error: No such keg: PREFIX/Cellar/nosuchone\n", 1},
		{"uninstall --force a formula", "uninstall", []string{"--force", "nosuchone"}, "", 0},

		{"uninstall --cask not installed", "uninstall", []string{"--cask", "1password-cli"}, "Error: Cask '1password-cli' is not installed.\n", 1},
		{"upgrade --cask not installed", "upgrade", []string{"--cask", "1password-cli"}, "Error: Cask '1password-cli' is not installed.\n", 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e, prefix := lookupEnv(t)
			got := runJSON(t, e, tt.cmd, append([]string{"-prefix", prefix}, tt.args...)...)
			prefixed := strings.ReplaceAll(got.stderr, prefix, "PREFIX")
			if prefixed != tt.stderr || got.status != tt.status || got.stdout != "" {
				t.Errorf("got status %d stdout %q stderr %q\nwant status %d stderr %q", got.status, got.stdout, prefixed, tt.status, tt.stderr)
			}
		})
	}
}

func TestLookupFailureOfAKnownFormulaThatIsNotInstalledSaysNoSuchKeg(t *testing.T) {
	for _, cmd := range []string{"uninstall", "link", "unlink", "upgrade"} {
		e, prefix := lookupEnv(t)
		got := runJSON(t, e, cmd, "-prefix", prefix, "node")
		want := "Error: No such keg: " + prefix + "/Cellar/node\n"
		if got.stderr != want || got.status != 1 {
			t.Errorf("%s node: status %d stderr %q, want %q", cmd, got.status, got.stderr, want)
		}
	}
}

func TestUninstallRemovesTheValidNamesBeforeReportingUnavailableOnes(t *testing.T) {
	e, prefix := linkStore(t)
	got := runJSON(t, e, "uninstall", "-prefix", prefix, "app", "nosuchthing")
	if want := "Error: No available formula with the name \"nosuchthing\".\n"; !strings.HasSuffix(got.stderr, want) || got.status != 1 {
		t.Errorf("status %d stderr %q", got.status, got.stderr)
	}
	if exists(t, prefix, "Cellar/app") {
		t.Error("app should have been uninstalled")
	}
}

func TestOutdatedNamedFormulae(t *testing.T) {
	e, prefix := linkStore(t)
	makeOutdated(t, e, prefix, "app")
	makeOutdated(t, e, prefix, "versioned")
	for _, tt := range []struct {
		name   string
		args   []string
		stdout string
		stderr string
		status int
	}{
		{"all", nil, "app\nversioned\n", "", 0},
		{"named and outdated", []string{"app"}, "app\n", "", 1},
		{"only the named one", []string{"versioned"}, "versioned\n", "", 1},
		{"named and current", []string{"vault"}, "", "", 0},
		{"mixed", []string{"app", "vault"}, "app\n", "", 1},
		{"duplicates and case", []string{"app", "APP"}, "app\n", "", 1},
		{"formula flag", []string{"--formula", "app"}, "app\n", "", 1},
		{"cask flag finds no such cask", []string{"--cask", "app"}, "", "Error: Cask 'app' is unavailable: No Cask with this name exists.\n", 1},
		{"one bad name fails before any output", []string{"app", "nosuchthing"}, "", "Error: No available formula with the name \"nosuchthing\".\n", 1},
		{"json", []string{"--json=v2", "app"}, "", "", 1},
		{"json of a current formula", []string{"--json=v2", "vault"}, "{\n  \"formulae\": [],\n  \"casks\": []\n}\n", "", 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := runJSON(t, e, "outdated", append([]string{"-prefix", prefix}, tt.args...)...)
			if tt.name == "json" {
				if !strings.Contains(got.stdout, "\"name\": \"app\"") || strings.Contains(got.stdout, "versioned") || got.status != 1 {
					t.Errorf("status %d stdout %q", got.status, got.stdout)
				}
				return
			}
			if got.stdout != tt.stdout || got.stderr != tt.stderr || got.status != tt.status {
				t.Errorf("got status %d stdout %q stderr %q\nwant status %d stdout %q stderr %q",
					got.status, got.stdout, got.stderr, tt.status, tt.stdout, tt.stderr)
			}
		})
	}
}

func TestOutdatedNamedCasks(t *testing.T) {
	_, e, prefix, _ := installedCasks(t, "app")
	makeCaskOutdated(t, prefix, "app")
	for _, tt := range []struct {
		args   []string
		stdout string
		stderr string
		status int
	}{
		{[]string{"app"}, "app\n", "", 1},
		{[]string{"--cask", "app"}, "app\n", "", 1},
		{[]string{"jq"}, "", "", 0},
		{[]string{"--formula", "app"}, "", "Error: No available formula with the name \"app\".\n", 1},
		{[]string{"--cask", "jq"}, "", "Error: Cask 'jq' is unavailable: No Cask with this name exists.\n", 1},
	} {
		got := runJSON(t, e, "outdated", append([]string{"-prefix", prefix}, tt.args...)...)
		if got.stdout != tt.stdout || got.stderr != tt.stderr || got.status != tt.status {
			t.Errorf("outdated %v: status %d stdout %q stderr %q\nwant status %d stdout %q stderr %q",
				tt.args, got.status, got.stdout, got.stderr, tt.status, tt.stdout, tt.stderr)
		}
	}
}
