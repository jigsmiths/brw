package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const (
	onRequestPoured  = `{"installed_on_request":true,"poured_from_bottle":true}`
	dependencyPoured = `{"installed_on_request":false,"poured_from_bottle":true}`
	onRequestBuilt   = `{"installed_on_request":true,"poured_from_bottle":false}`
	dependencyBuilt  = `{"installed_on_request":false,"poured_from_bottle":false}`
)

// Modification times run alpha (oldest) to eps (newest).
func optionsPrefix(t *testing.T) string {
	t.Helper()
	prefix := t.TempDir()
	for i, f := range []struct{ name, receipt string }{
		{"alpha", onRequestPoured},
		{"beta", dependencyPoured},
		{"gamma", onRequestBuilt},
		{"delta", dependencyBuilt},
		{"eps", ""},
	} {
		keg := filepath.Join(prefix, "Cellar", f.name, "1.0")
		if f.receipt == "" {
			writeFile(t, filepath.Join(keg, "bin", f.name), "x")
		} else {
			writeFile(t, filepath.Join(keg, "INSTALL_RECEIPT.json"), f.receipt)
		}
		mtime := time.Unix(1_700_000_000+int64(i)*1000, 0)
		if err := os.Chtimes(filepath.Join(prefix, "Cellar", f.name), mtime, mtime); err != nil {
			t.Fatal(err)
		}
	}
	meta := filepath.Join(prefix, "Caskroom/slack/.metadata", slackVersion, "20261117083153.956/Casks/slack.json")
	writeFile(t, meta, "{}")
	writeFile(t, filepath.Join(prefix, "Caskroom/slack", slackVersion, "Slack.app/Contents/Info.plist"), "x")
	return prefix
}

func listExact(t *testing.T, e *env, prefix string, args ...string) (out, stderr string, status int) {
	t.Helper()
	if e == nil {
		e = &env{host: mac}
	}
	e.err = &bytes.Buffer{}
	out, err := runCmd(t, e, "list", append([]string{"-prefix", prefix}, args...)...)
	var rest bytes.Buffer
	status = exitStatus(&rest, err)
	return out, e.err.(*bytes.Buffer).String() + rest.String(), status
}

func TestListLsFlagsOrderAndKinds(t *testing.T) {
	prefix := optionsPrefix(t)
	const formulae = "alpha\nbeta\ndelta\neps\ngamma\n"
	const formulaeNewestFirst = "eps\ndelta\ngamma\nbeta\nalpha\n"
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"-1"}, formulae + "slack\n"},
		{[]string{"-1", "--formula"}, formulae},
		{[]string{"-1", "--cask"}, "slack\n"},
		{[]string{"-r"}, "gamma\neps\ndelta\nbeta\nalpha\nslack\n"},
		{[]string{"-r", "--formula"}, "gamma\neps\ndelta\nbeta\nalpha\n"},
		{[]string{"-t"}, formulaeNewestFirst + "slack\n"},
		{[]string{"-t", "--formula"}, formulaeNewestFirst},
		{[]string{"-rt", "--formula"}, "alpha\nbeta\ngamma\ndelta\neps\n"},
		{[]string{"-r", "-t", "--formula"}, "alpha\nbeta\ngamma\ndelta\neps\n"},
		{[]string{"-1", "-r", "-t", "--formulae"}, "alpha\nbeta\ngamma\ndelta\neps\n"},
		{[]string{"-1q"}, formulae + "slack\n"},
	} {
		got, stderr, status := listExact(t, nil, prefix, tt.args...)
		if got != tt.want || stderr != "" || status != 0 {
			t.Errorf("list %v = %q, stderr %q, status %d; want %q", tt.args, got, stderr, status, tt.want)
		}
	}
}

// Alone, brew hands ls the flags as typed. BSD ls lets a later -1 undo -l, GNU ls keeps the long format.
func TestListLsFlagsAreNotReordered(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("needs BSD ls, where a later -1 overrides -l")
	}
	prefix := optionsPrefix(t)
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"-l", "-1"}, "alpha\nbeta\ndelta\neps\ngamma\nslack\n"},
		{[]string{"-l1"}, "alpha\nbeta\ndelta\neps\ngamma\nslack\n"},
		{[]string{"-l", "-1", "--cask"}, "slack\n"},
	} {
		if got, stderr, status := listExact(t, nil, prefix, tt.args...); got != tt.want || stderr != "" || status != 0 {
			t.Errorf("list %v = %q, stderr %q, status %d; want %q", tt.args, got, stderr, status, tt.want)
		}
	}
}

func TestListLongFormat(t *testing.T) {
	prefix := optionsPrefix(t)
	for _, args := range [][]string{{"-l"}, {"-1", "-l"}, {"-l", "-1", "-q"}, {"-1l"}, {"-lt"}, {"-lr"}} {
		got, stderr, status := listExact(t, nil, prefix, args...)
		if stderr != "" || status != 0 {
			t.Fatalf("list %v: stderr %q, status %d", args, stderr, status)
		}
		var rows, dirs int
		for line := range strings.SplitSeq(strings.TrimSpace(got), "\n") {
			if strings.HasPrefix(line, "total ") {
				continue
			}
			rows++
			if strings.HasPrefix(line, "d") {
				dirs++
			}
		}
		if rows != 6 || dirs != 6 {
			t.Errorf("list %v printed %d rows, %d directories, want 6 of each:\n%s", args, rows, dirs, got)
		}
	}
	got, _, _ := listExact(t, nil, prefix, "-l", "--cask")
	if fields := strings.Fields(got); len(fields) == 0 || fields[len(fields)-1] != "slack" {
		t.Errorf("list -l --cask = %q", got)
	}
}

func TestListLsFlagsOnTerminal(t *testing.T) {
	prefix := optionsPrefix(t)
	e := &env{host: mac, tty: true, termWidth: func() int { return 40 }}
	got, _, status := listExact(t, e, prefix, "-r")
	if status != 0 || !strings.HasPrefix(got, "==> Formulae\n") || !strings.Contains(got, "\n\n==> Casks\nslack\n") {
		t.Fatalf("list -r on a terminal = %q, status %d", got, status)
	}
	formulae, _, _ := strings.Cut(strings.TrimPrefix(got, "==> Formulae\n"), "\n\n")
	if n := len(strings.Split(strings.TrimSpace(formulae), "\n")); n >= 5 {
		t.Errorf("formulae on a terminal take %d lines, want columns:\n%s", n, formulae)
	}
	got, _, _ = listExact(t, e, prefix, "-r", "--formula")
	if strings.Contains(got, "==>") || strings.Contains(got, "slack") {
		t.Errorf("list -r --formula on a terminal = %q", got)
	}
	// Any other option moves brew off its fast path, which is the one that makes columns.
	if got, _, _ := listExact(t, e, prefix, "-r", "-q"); !strings.HasPrefix(got, "==> Formulae\ngamma\neps\ndelta\nbeta\nalpha\n\n") {
		t.Errorf("list -r -q on a terminal = %q", got)
	}
}

func TestListLsFlagsSkipEmptyKinds(t *testing.T) {
	prefix := t.TempDir()
	for _, args := range [][]string{{"-1"}, {"-l"}, {"-r", "--cask"}, {"-t", "--formula"}} {
		if got, stderr, status := listExact(t, nil, prefix, args...); got != "" || stderr != "" || status != 0 {
			t.Errorf("list %v on an empty prefix = %q, stderr %q, status %d", args, got, stderr, status)
		}
	}
}

func TestListLsFlagsIgnoredWithNames(t *testing.T) {
	prefix := optionsPrefix(t)
	want, wantStderr, _ := listExact(t, nil, prefix, "alpha")
	for _, args := range [][]string{{"-1", "alpha"}, {"-l", "alpha"}, {"-r", "-t", "alpha"}} {
		if got, stderr, status := listExact(t, nil, prefix, args...); got != want || stderr != wantStderr || status != 0 {
			t.Errorf("list %v = %q, stderr %q, status %d; want %q", args, got, stderr, status, want)
		}
	}
	if got, stderr, status := listExact(t, nil, prefix, "-l", "--formula", "alpha"); got != want || stderr != "" || status != 0 {
		t.Errorf("list -l --formula alpha = %q, stderr %q, status %d", got, stderr, status)
	}
	if got, _, _ := listExact(t, nil, prefix, "-1", "--full-name", "alpha"); got != "alpha\n" {
		t.Errorf("list -1 --full-name alpha = %q", got)
	}
}

func TestListFilterFlags(t *testing.T) {
	prefix := optionsPrefix(t)
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"--installed-on-request"}, "alpha\ngamma\n"},
		{[]string{"--no-installed-on-request"}, "beta\ndelta\neps\n"},
		{[]string{"--poured-from-bottle"}, "alpha\nbeta\n"},
		{[]string{"--built-from-source"}, "delta\neps\ngamma\n"},
		{[]string{"--installed-on-request", "--formula"}, "alpha\ngamma\n"},
		{[]string{"--installed-on-request", "--installed-on-request"}, "alpha\ngamma\n"},
		{[]string{"--installed-on-request", "-1"}, "alpha\ngamma\n"},
		{[]string{"--installed-on-request", "-r"}, "gamma\nalpha\n"},
		{[]string{"--installed-on-request", "-t"}, "gamma\nalpha\n"},
		{[]string{"--built-from-source", "-t"}, "eps\ndelta\ngamma\n"},
		{[]string{"--built-from-source", "-rt"}, "gamma\ndelta\neps\n"},
		{[]string{"--installed-on-request", "--poured-from-bottle"},
			"alpha: installed on request, poured from bottle\nbeta: poured from bottle\ngamma: installed on request\n"},
		{[]string{"--installed-on-request", "--no-installed-on-request"},
			"alpha: installed on request\nbeta: installed as dependency\ndelta: installed as dependency\n" +
				"eps: installed as dependency\ngamma: installed on request\n"},
		{[]string{"--no-installed-on-request", "--built-from-source", "-r"},
			"gamma: built from source\neps: installed as dependency, built from source\n" +
				"delta: installed as dependency, built from source\nbeta: installed as dependency\n"},
		{[]string{"--poured-from-bottle", "--built-from-source"},
			"alpha: poured from bottle\nbeta: poured from bottle\ndelta: built from source\neps: built from source\ngamma: built from source\n"},
	} {
		got, stderr, status := listExact(t, nil, prefix, tt.args...)
		if got != tt.want || stderr != "" || status != 0 {
			t.Errorf("list %v = %q, stderr %q, status %d; want %q", tt.args, got, stderr, status, tt.want)
		}
	}
}

func TestListFilterUsesTheDefaultKegReceipt(t *testing.T) {
	prefix := optionsPrefix(t)
	writeFile(t, filepath.Join(prefix, "Cellar/multi/1.0/INSTALL_RECEIPT.json"), onRequestPoured)
	writeFile(t, filepath.Join(prefix, "Cellar/multi/2.0/INSTALL_RECEIPT.json"), dependencyBuilt)
	got, _, _ := listExact(t, nil, prefix, "--built-from-source", "-t")
	if !strings.Contains(got, "multi\n") {
		t.Errorf("--built-from-source = %q, want multi from its latest keg", got)
	}
	if got, _, _ := listExact(t, nil, prefix, "--poured-from-bottle"); strings.Contains(got, "multi") {
		t.Errorf("--poured-from-bottle = %q, want no multi", got)
	}
}

func TestListFilterFullName(t *testing.T) {
	prefix := optionsPrefix(t)
	writeFile(t, filepath.Join(prefix, "Cellar/tapped/1.0/INSTALL_RECEIPT.json"),
		`{"installed_on_request":true,"source":{"tap":"user/repo"}}`)
	got, stderr, status := listExact(t, nil, prefix, "--installed-on-request", "--full-name")
	if want := "alpha\ngamma\nuser/repo/tapped\n"; got != want || stderr != "" || status != 0 {
		t.Errorf("--installed-on-request --full-name = %q, stderr %q, status %d; want %q", got, stderr, status, want)
	}
	got, _, _ = listExact(t, nil, prefix, "--installed-on-request", "--poured-from-bottle", "--full-name")
	if !strings.Contains(got, "user/repo/tapped: installed on request\n") {
		t.Errorf("--full-name with two filters = %q", got)
	}
}

func TestListFilterErrors(t *testing.T) {
	prefix := optionsPrefix(t)
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"--installed-on-request", "alpha"}, "Cannot use `--installed-on-request` with formula arguments."},
		{[]string{"--installed-on-request", "--formula", "alpha"}, "Cannot use `--installed-on-request` with formula arguments."},
		{[]string{"--built-from-source", "--no-installed-on-request", "nosuch"},
			"Cannot use `--no-installed-on-request`, `--built-from-source` with formula arguments."},
	} {
		got, stderr, status := listExact(t, nil, prefix, tt.args...)
		if got != "" || stderr != "Error: Invalid usage: "+tt.want+"\n" || status != 1 {
			t.Errorf("list %v = %q, stderr %q, status %d", tt.args, got, stderr, status)
		}
	}
	got, stderr, status := listExact(t, nil, prefix, "--installed-as-dependency")
	want := "Error: Calling the `--installed-as-dependency` switch is disabled! Use --no-installed-on-request instead.\n"
	if got != "" || stderr != want || status != 1 {
		t.Errorf("--installed-as-dependency = %q, stderr %q, status %d", got, stderr, status)
	}
}

func TestListOptionConflictsFollowBrew(t *testing.T) {
	prefix := optionsPrefix(t)
	for _, tt := range []struct {
		args       []string
		first, sec string
	}{
		{[]string{"--formula", "--cask"}, "--formula", "--cask"},
		{[]string{"--multiple", "--cask"}, "--multiple", "--cask"},
		{[]string{"--multiple", "--pinned"}, "--pinned", "--multiple"},
		{[]string{"--installed-on-request", "--cask"}, "--cask", "--installed-on-request"},
		{[]string{"--versions", "--poured-from-bottle"}, "--versions", "--poured-from-bottle"},
		{[]string{"--multiple", "--built-from-source"}, "--multiple", "--built-from-source"},
		{[]string{"--no-installed-on-request", "--pinned"}, "--pinned", "--no-installed-on-request"},
		{[]string{"-l", "--installed-on-request"}, "-l", "--installed-on-request"},
		{[]string{"--installed-on-request", "--versions", "--cask"}, "--cask", "--installed-on-request"},
		{[]string{"--multiple", "--cask", "--installed-on-request"}, "--multiple", "--cask"},
		{[]string{"-1", "--versions"}, "--versions", "-1"},
		{[]string{"-l", "--multiple"}, "--multiple", "-l"},
		{[]string{"-r", "--pinned"}, "--pinned", "-r"},
		{[]string{"-t", "--pinned", "--versions"}, "--versions", "-t"},
		{[]string{"--full-name", "-l"}, "--full-name", "-l"},
		{[]string{"--full-name", "-r"}, "--full-name", "-r"},
		{[]string{"-t", "--full-name"}, "--full-name", "-t"},
		{[]string{"--full-name", "--versions"}, "--full-name", "--versions"},
		{[]string{"--full-name", "--pinned"}, "--full-name", "--pinned"},
		{[]string{"--versions", "-l", "--full-name"}, "--versions", "-l"},
	} {
		got, stderr, status := listExact(t, nil, prefix, tt.args...)
		want := "Error: Invalid usage: Options " + tt.first + " and " + tt.sec + " are mutually exclusive.\n"
		if got != "" || stderr != want || status != 1 {
			t.Errorf("list %v = %q, stderr %q, status %d; want stderr %q", tt.args, got, stderr, status, want)
		}
	}
}

func TestListAllowedCombinations(t *testing.T) {
	prefix := optionsPrefix(t)
	for _, args := range [][]string{
		{"-1", "--full-name"}, {"-1", "--formula", "--installed-on-request"}, {"--versions", "--cask"},
		{"--pinned", "--versions"}, {"--versions", "--multiple"}, {"-1", "-l", "-r", "-t"},
	} {
		if _, stderr, status := listExact(t, nil, prefix, args...); stderr != "" || status != 0 {
			t.Errorf("list %v: stderr %q, status %d", args, stderr, status)
		}
	}
}
