package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const slackVersion = "4.53.292"

func listPrefix(t *testing.T) string {
	t.Helper()
	prefix := prefixWith(t, map[string]string{"jq@1.8.2": "jq", "age@1.0": "age"})
	keg := filepath.Join(prefix, "Cellar/jq/1.8.2")
	for _, f := range []string{"bin/jq", "share/man/man1/jq.1", ".brew/jq.rb", ".DS_Store", "lib/.DS_Store"} {
		writeFile(t, filepath.Join(keg, f), "x")
	}
	if err := os.Symlink("bin", filepath.Join(keg, "sbin")); err != nil {
		t.Fatal(err)
	}
	meta := filepath.Join(prefix, "Caskroom/slack/.metadata")
	writeFile(t, filepath.Join(meta, slackVersion, "20261117083153.956/Casks/slack.json"), "{}")
	writeFile(t, filepath.Join(meta, "INSTALL_RECEIPT.json"), "{}")
	writeFile(t, filepath.Join(prefix, "Caskroom/slack", slackVersion, "Slack.app/Contents/Info.plist"), "x")
	return prefix
}

type listResult struct {
	out    []string
	stderr string
	status int
}

func listNames(t *testing.T, prefix string, args ...string) listResult {
	t.Helper()
	e := &env{host: mac, client: apiServer(t), err: &bytes.Buffer{}}
	out, err := runCmd(t, e, "list", append([]string{"-prefix", prefix}, args...)...)
	var stderr bytes.Buffer
	status := exitStatus(&stderr, err)
	return listResult{out: strings.Fields(out), stderr: e.err.(*bytes.Buffer).String() + stderr.String(), status: status}
}

func listPaths(prefix string, rels ...string) []string {
	var out []string
	for _, r := range rels {
		out = append(out, filepath.Join(prefix, r))
	}
	return out
}

func sorted(s []string) []string {
	s = slices.Clone(s)
	slices.Sort(s)
	return s
}

func wantList(t *testing.T, got listResult, out []string, stderr string, status int) {
	t.Helper()
	if !slices.Equal(got.out, out) || got.stderr != stderr || got.status != status {
		t.Errorf("got out %q stderr %q status %d\nwant out %q stderr %q status %d", got.out, got.stderr, got.status, out, stderr, status)
	}
}

func TestListFormulaNamesPrintsKegFiles(t *testing.T) {
	prefix := listPrefix(t)
	want := listPaths(prefix, "Cellar/jq/1.8.2/.brew/jq.rb", "Cellar/jq/1.8.2/INSTALL_RECEIPT.json", "Cellar/jq/1.8.2/bin/jq",
		"Cellar/jq/1.8.2/sbin", "Cellar/jq/1.8.2/share/man/man1/jq.1")
	for _, name := range []string{"jq", "JQ", "homebrew/core/jq", "--formula jq"} {
		got := listNames(t, prefix, strings.Fields(name)...)
		got.out = sorted(got.out)
		wantList(t, got, want, "", 0)
	}
	got := listNames(t, prefix, "jq", "jq")
	if len(got.out) != len(want) {
		t.Errorf("a repeated name listed %d files, want %d", len(got.out), len(want))
	}
}

func TestListCaskNamesPrintsCaskroomFiles(t *testing.T) {
	prefix := listPrefix(t)
	want := listPaths(prefix, "Caskroom/slack/.metadata/INSTALL_RECEIPT.json",
		"Caskroom/slack/.metadata/"+slackVersion+"/20261117083153.956/Casks/slack.json",
		"Caskroom/slack/"+slackVersion+"/Slack.app/Contents/Info.plist")
	for _, args := range [][]string{{"slack"}, {"--cask", "slack"}} {
		got := listNames(t, prefix, args...)
		got.out = sorted(got.out)
		wantList(t, got, sorted(want), "", 0)
	}
}

func TestListMixedNamesPrintsFormulaeFirst(t *testing.T) {
	prefix := listPrefix(t)
	got := listNames(t, prefix, "slack", "jq")
	if got.status != 0 || len(got.out) != 8 {
		t.Fatalf("got %q stderr %q status %d", got.out, got.stderr, got.status)
	}
	if !strings.Contains(got.out[0], "/Cellar/jq/") || !strings.Contains(got.out[7], "/Caskroom/slack/") {
		t.Errorf("formulae should come first: %q", got.out)
	}
}

func TestListNamesErrors(t *testing.T) {
	prefix := listPrefix(t)
	for _, tt := range []struct {
		args   []string
		stderr string
	}{
		{[]string{"jqq"}, "Error: No available formula with the name \"jqq\". Did you mean jq?\n"},
		{[]string{"jqq", "jq"}, "Error: No available formula with the name \"jqq\". Did you mean jq?\n"},
		{[]string{"node"}, "Error: No such keg: " + prefix + "/Cellar/node\n"},
		{[]string{"--formula", "node"}, "Error: No such keg: " + prefix + "/Cellar/node\n"},
		{[]string{"--formula", "jqq"}, "Error: No such keg: " + prefix + "/Cellar/jqq\n"},
		{[]string{"--formula", "slack"}, "Error: No such keg: " + prefix + "/Cellar/slack\n"},
		{[]string{"--cask", "jq"}, "Error: Cask 'jq' is unavailable: No Cask with this name exists.\n"},
		{[]string{"--cask", "1password-cli"}, "Error: Cask '1password-cli' is not installed.\n"},
		{[]string{"1password-cli"}, "Error: Cask '1password-cli' is not installed.\n"},
		{[]string{"--cask", "1password-cli", "jq"}, "Error: Cask 'jq' is unavailable: No Cask with this name exists.\n"},
	} {
		got := listNames(t, prefix, tt.args...)
		wantList(t, got, nil, tt.stderr, 1)
	}
}

func TestListQualifiedUnknownNameSaysFormulaOrCask(t *testing.T) {
	got := listNames(t, listPrefix(t), "homebrew/core/jqq")
	if got.status != 1 || !strings.HasPrefix(got.stderr, "Error: No available formula or cask with the name \"homebrew/core/jqq\".") {
		t.Errorf("stderr %q status %d", got.stderr, got.status)
	}
	got = listNames(t, listPrefix(t), "--formula", "homebrew/core/jqq")
	if got.status != 1 || !strings.HasPrefix(got.stderr, "Error: No available formula with the name \"homebrew/core/jqq\".") {
		t.Errorf("--formula: stderr %q status %d", got.stderr, got.status)
	}
}

func TestListNamesPrintsFormulaeBeforeACaskError(t *testing.T) {
	prefix := listPrefix(t)
	got := listNames(t, prefix, "1password-cli", "jq")
	if got.status != 1 || got.stderr != "Error: Cask '1password-cli' is not installed.\n" || len(got.out) != 5 {
		t.Errorf("got %q stderr %q status %d", got.out, got.stderr, got.status)
	}
}

func TestListVersionsNames(t *testing.T) {
	prefix := listPrefix(t)
	for _, tt := range []struct {
		args   []string
		out    []string
		status int
	}{
		{[]string{"--versions", "jq"}, []string{"jq", "1.8.2"}, 0},
		{[]string{"--versions", "jq", "jq"}, []string{"jq", "1.8.2", "jq", "1.8.2"}, 0},
		{[]string{"--versions", "jq", "age"}, []string{"age", "1.0", "jq", "1.8.2"}, 0},
		{[]string{"--versions", "jq", "nosuch"}, []string{"jq", "1.8.2"}, 1},
		{[]string{"--versions", "nosuch"}, nil, 1},
		{[]string{"--versions", "slack"}, nil, 1},
		{[]string{"--versions", "--formula", "slack", "jq"}, []string{"jq", "1.8.2"}, 1},
		{[]string{"--versions", "--cask", "slack"}, []string{"slack", slackVersion}, 0},
		{[]string{"--versions", "--cask", "jq"}, nil, 1},
		{[]string{"--versions", "--cask", "nosuch", "slack"}, []string{"slack", slackVersion}, 1},
	} {
		got := listNames(t, prefix, tt.args...)
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) { wantList(t, got, tt.out, "", tt.status) })
	}
}

func TestListWarnsWhenAFormulaShadowsACask(t *testing.T) {
	prefix := listPrefix(t)
	writeFile(t, filepath.Join(prefix, "Cellar/1password-cli/1.0/INSTALL_RECEIPT.json"), "{}")
	warning := "Warning: Treating 1password-cli as a formula. For the cask, use homebrew/cask/1password-cli or specify the `--cask` flag. To silence this message, use the `--formula` flag.\n"
	wantList(t, listNames(t, prefix, "1password-cli"), listPaths(prefix, "Cellar/1password-cli/1.0/INSTALL_RECEIPT.json"), warning, 0)
	wantList(t, listNames(t, prefix, "--formula", "1password-cli"), listPaths(prefix, "Cellar/1password-cli/1.0/INSTALL_RECEIPT.json"), "", 0)
}

func TestListFullNameUsesTheInstalledTap(t *testing.T) {
	prefix := listPrefix(t)
	writeFile(t, filepath.Join(prefix, "Cellar/tapped/1.0/INSTALL_RECEIPT.json"), `{"source":{"tap":"user/repo"}}`)
	wantList(t, listNames(t, prefix, "--full-name", "tapped"), []string{"user/repo/tapped"}, "", 0)
}

func TestListEmptyRack(t *testing.T) {
	prefix := listPrefix(t)
	if err := os.MkdirAll(filepath.Join(prefix, "Cellar/empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	wantList(t, listNames(t, prefix, "--versions", "empty"), []string{"empty"}, "", 0)
	wantList(t, listNames(t, prefix, "--pinned", "empty"), nil, "Warning: empty not pinned\n", 0)
	wantList(t, listNames(t, prefix, "--full-name", "--formula"), []string{"age", "jq"}, "", 0)
}

func TestListMultiple(t *testing.T) {
	prefix := listPrefix(t)
	writeFile(t, filepath.Join(prefix, "Cellar/jq/1.7/bin/jq"), "x")
	for _, tt := range []struct {
		args []string
		out  []string
	}{
		{[]string{"--multiple"}, []string{"jq", "1.7", "1.8.2"}},
		{[]string{"--multiple", "jq"}, []string{"jq", "1.7", "1.8.2"}},
		{[]string{"--multiple", "age"}, nil},
		{[]string{"--multiple", "--formula"}, []string{"jq", "1.7", "1.8.2"}},
	} {
		got := listNames(t, prefix, tt.args...)
		got.out = sorted(got.out)
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) { wantList(t, got, sorted(tt.out), "", 0) })
	}
	if got := listNames(t, prefix, "--multiple", "nosuch"); got.status != 1 || len(got.out) != 0 {
		t.Errorf("--multiple nosuch = %q status %d", got.out, got.status)
	}
}

func TestListOptionConflicts(t *testing.T) {
	prefix := listPrefix(t)
	for _, args := range [][]string{
		{"--multiple", "--cask"},
		{"--multiple", "--pinned"},
		{"--full-name", "--versions"},
		{"--full-name", "--multiple"},
		{"--full-name", "--pinned"},
	} {
		got := listNames(t, prefix, args...)
		if got.status != 1 || !strings.Contains(got.stderr, "mutually exclusive") {
			t.Errorf("list %v: stderr %q status %d", args, got.stderr, got.status)
		}
	}
}

func TestListPinnedNames(t *testing.T) {
	prefix := listPrefix(t)
	warn := func(name string) string { return "Warning: " + name + " not pinned\n" }
	wantList(t, listNames(t, prefix, "--pinned", "jq"), nil, warn("jq"), 0)
	wantList(t, listNames(t, prefix, "--pinned", "slack"), nil, warn("slack"), 0)
	wantList(t, listNames(t, prefix, "--pinned", "--cask", "slack"), nil, warn("slack"), 0)
	wantList(t, listNames(t, prefix, "--pinned", "--formula", "jq"), nil, warn("jq"), 0)
	wantList(t, listNames(t, prefix, "--pinned", "nosuch"), nil, "", 1)
	wantList(t, listNames(t, prefix, "--pinned", "--formula", "slack"), nil, "", 1)
	wantList(t, listNames(t, prefix, "--pinned", "--cask", "jq"), nil, "", 1)

	pins := filepath.Join(prefix, "var/homebrew")
	if err := os.MkdirAll(filepath.Join(pins, "pinned"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../../../Cellar/jq/1.8.2", filepath.Join(pins, "pinned/jq")); err != nil {
		t.Fatal(err)
	}
	wantList(t, listNames(t, prefix, "--pinned", "jq"), []string{"jq"}, "", 0)
	wantList(t, listNames(t, prefix, "--pinned", "--versions", "jq"), []string{"jq", "1.8.2"}, "", 0)
	wantList(t, listNames(t, prefix, "--pinned", "jq", "age"), []string{"jq"}, warn("age"), 0)
	wantList(t, listNames(t, prefix, "--pinned", "jq", "nosuch"), []string{"jq"}, "", 1)

	if err := os.MkdirAll(filepath.Join(pins, "pinned_casks"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../../../Caskroom/slack/"+slackVersion, filepath.Join(pins, "pinned_casks/slack")); err != nil {
		t.Fatal(err)
	}
	wantList(t, listNames(t, prefix, "--pinned", "slack"), []string{"slack"}, "", 0)
	wantList(t, listNames(t, prefix, "--pinned", "--cask", "slack"), []string{"slack"}, "", 0)
	wantList(t, listNames(t, prefix, "--pinned", "--versions", "--cask", "slack"), []string{"slack", slackVersion}, "", 0)
	wantList(t, listNames(t, prefix, "--pinned"), []string{"jq", "slack"}, "", 0)
	wantList(t, listNames(t, prefix, "--pinned", "--cask"), []string{"slack"}, "", 0)
	wantList(t, listNames(t, prefix, "--pinned", "--formula"), []string{"jq"}, "", 0)
}

func TestListFullName(t *testing.T) {
	prefix := listPrefix(t)
	wantList(t, listNames(t, prefix, "--full-name"), []string{"age", "jq", "slack"}, "", 0)
	wantList(t, listNames(t, prefix, "--full-name", "--formula"), []string{"age", "jq"}, "", 0)
	wantList(t, listNames(t, prefix, "--full-name", "--cask"), []string{"slack"}, "", 0)
	wantList(t, listNames(t, prefix, "--full-name", "jq"), []string{"jq"}, "", 0)
	wantList(t, listNames(t, prefix, "--full-name", "homebrew/core/jq"), []string{"jq"}, "", 0)
	wantList(t, listNames(t, prefix, "--full-name", "--cask", "slack"), []string{"slack"}, "", 0)
	wantList(t, listNames(t, prefix, "--full-name", "slack"), nil, "Error: No available formula with the name \"slack\".\n", 1)
	wantList(t, listNames(t, prefix, "--full-name", "--cask", "jq"), nil, "Error: Cask 'jq' is unavailable: No Cask with this name exists.\n", 1)
}

func TestListFullNameQualifiesTapFormulae(t *testing.T) {
	prefix := listPrefix(t)
	writeFile(t, filepath.Join(prefix, "Cellar/tapped/1.0/INSTALL_RECEIPT.json"), `{"source":{"tap":"user/repo"}}`)
	writeFile(t, filepath.Join(prefix, "Cellar/odd/1.0/INSTALL_RECEIPT.json"), `{"source":{"tap":"homebrew/core"}}`)
	wantList(t, listNames(t, prefix, "--full-name", "--formula"), []string{"age", "jq", "odd", "user/repo/tapped"}, "", 0)
}
