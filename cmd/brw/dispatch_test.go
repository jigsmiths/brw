package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jigsmiths/brw/internal/cellar"
)

// fakeSystem answers the machine questions from tables.
type fakeSystem struct {
	outputs map[string]string
	parent  string
	exe     string
	cpus    int
	built   cellar.BuiltOn
}

func (f fakeSystem) output(name string, args ...string) (string, error) {
	if out, ok := f.outputs[strings.Join(append([]string{name}, args...), " ")]; ok {
		return out, nil
	}
	return "", errors.New("no such command in the fake system")
}
func (f fakeSystem) parentProcessName() string { return f.parent }
func (f fakeSystem) executablePath() string    { return f.exe }
func (f fakeSystem) cpuCount() int             { return f.cpus }
func (f fakeSystem) builtOn() cellar.BuiltOn   { return f.built }

// dispatchEnv is an env over a throwaway prefix, with the cache and prefix variables pinned.
func dispatchEnv(t *testing.T) (*env, string) {
	t.Helper()
	prefix := t.TempDir()
	t.Setenv("HOMEBREW_PREFIX", "")
	t.Setenv("HOMEBREW_CACHE", filepath.Join(t.TempDir(), "cache"))
	client := apiServer(t)
	client.HTTP = &http.Client{Transport: loopbackOnly{}}
	return &env{host: mac, client: client, defaultPrefix: prefix, sys: fakeSystem{}}, prefix
}

// loopbackOnly lets the test API server answer and keeps everything else offline.
type loopbackOnly struct{}

func (loopbackOnly) RoundTrip(r *http.Request) (*http.Response, error) {
	if strings.HasPrefix(r.URL.Host, "127.0.0.1") {
		return http.DefaultTransport.RoundTrip(r)
	}
	return nil, errors.New("offline")
}

func reportOf(t *testing.T, err error) string {
	t.Helper()
	r, ok := errors.AsType[reportedError](err)
	if !ok {
		t.Fatalf("err = %v, want a reportedError", err)
	}
	var b strings.Builder
	r.report(&b)
	return strings.TrimSuffix(b.String(), "\n")
}

func TestPathCommandsPrintTheirLocations(t *testing.T) {
	e, prefix := dispatchEnv(t)
	cache := os.Getenv("HOMEBREW_CACHE")
	for cmd, want := range map[string]string{
		"--prefix":     prefix,
		"--cellar":     prefix + "/Cellar",
		"--caskroom":   prefix + "/Caskroom",
		"--repository": prefix,
		"--taps":       prefix + "/Library/Taps",
		"--cache":      cache,
	} {
		got, err := runCmd(t, e, cmd)
		if err != nil || got != want+"\n" {
			t.Errorf("%s = %q, %v, want %q", cmd, got, err, want)
		}
	}
	if got, err := runCmd(t, e, "--repo"); err != nil || got != prefix+"\n" {
		t.Errorf("--repo = %q, %v", got, err)
	}
}

func TestPathCommandsHonourTheHomebrewPrefixVariable(t *testing.T) {
	e, _ := dispatchEnv(t)
	other := t.TempDir()
	t.Setenv("HOMEBREW_PREFIX", other)
	if got, err := runCmd(t, e, "--prefix"); err != nil || got != other+"\n" {
		t.Errorf("--prefix = %q, %v, want %q", got, err, other)
	}
	if got, err := runCmd(t, e, "--cellar"); err != nil || got != other+"/Cellar\n" {
		t.Errorf("--cellar = %q, %v", got, err)
	}
}

func TestCellarPrefersTheRepositoryCellar(t *testing.T) {
	e, prefix := dispatchEnv(t)
	if err := os.MkdirAll(filepath.Join(prefix, "Homebrew", "Library", "Taps"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(prefix, "Homebrew", "Cellar"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got, err := runCmd(t, e, "--cellar"); err != nil || got != prefix+"/Homebrew/Cellar\n" {
		t.Errorf("--cellar = %q, %v", got, err)
	}
}

func TestPrefixAndCellarOfFormulae(t *testing.T) {
	e, prefix := dispatchEnv(t)
	if got, err := runCmd(t, e, "--prefix", "jq", "node"); err != nil || got != prefix+"/opt/jq\n"+prefix+"/opt/node\n" {
		t.Errorf("--prefix jq node = %q, %v", got, err)
	}
	if got, err := runCmd(t, e, "--cellar", "jq"); err != nil || got != prefix+"/Cellar/jq\n" {
		t.Errorf("--cellar jq = %q, %v", got, err)
	}
	_, err := runCmd(t, e, "--prefix", "jq", "nonexistentzz")
	if got := reportOf(t, err); got != `Error: No available formula with the name "nonexistentzz".` {
		t.Errorf("report = %q", got)
	}
}

func TestPrefixSuggestsSimilarFormulae(t *testing.T) {
	e, _ := dispatchEnv(t)
	_, err := runCmd(t, e, "--prefix", "jqq")
	if got := reportOf(t, err); !strings.HasPrefix(got, `Error: No available formula with the name "jqq". Did you mean jq`) {
		t.Errorf("report = %q", got)
	}
}

func TestPrefixOfAnInstalledFormulaTheIndexLacks(t *testing.T) {
	e, prefix := dispatchEnv(t)
	keg := filepath.Join(prefix, "Cellar", "gone", "1.0")
	if err := os.MkdirAll(keg, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(prefix, "opt"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(keg, filepath.Join(prefix, "opt", "gone-alias")); err != nil {
		t.Fatal(err)
	}
	if got, err := runCmd(t, e, "--prefix", "gone-alias"); err != nil || got != prefix+"/opt/gone\n" {
		t.Errorf("--prefix gone-alias = %q, %v", got, err)
	}
}

func TestPrefixInstalled(t *testing.T) {
	e, prefix := dispatchEnv(t)
	if err := os.MkdirAll(filepath.Join(prefix, "opt", "jq"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got, err := runCmd(t, e, "--prefix", "--installed", "jq"); err != nil || got != prefix+"/opt/jq\n" {
		t.Errorf("--installed jq = %q, %v", got, err)
	}
	got, err := runCmd(t, e, "--prefix", "--installed", "jq", "node")
	if got != prefix+"/opt/jq\n" || reportOf(t, err) != "Error: The following formulae are not installed:\nnode" {
		t.Errorf("--installed jq node = %q, %v", got, err)
	}
	_, err = runCmd(t, e, "--prefix", "--installed")
	if got := reportOf(t, err); !strings.HasSuffix(got, "Error: Invalid usage: `--installed` requires a formula argument.") {
		t.Errorf("report = %q", got)
	}
	_, err = runCmd(t, e, "--prefix", "--unbrewed", "jq")
	if got := reportOf(t, err); !strings.HasSuffix(got, "Error: Invalid usage: `--unbrewed` does not take a formula argument.") {
		t.Errorf("report = %q", got)
	}
	_, err = runCmd(t, e, "--prefix", "--unbrewed", "--installed")
	if got := reportOf(t, err); !strings.HasSuffix(got, "Error: Invalid usage: Options --unbrewed and --installed are mutually exclusive.") {
		t.Errorf("report = %q", got)
	}
}

func TestInvalidOptionPrintsTheHelpFirst(t *testing.T) {
	e, _ := dispatchEnv(t)
	_, err := runCmd(t, e, "--cellar", "--foo")
	got := reportOf(t, err)
	if !strings.HasPrefix(got, "Usage: brw --cellar [formula ...]\n\nDisplay brw's Cellar path.") ||
		!strings.HasSuffix(got, "  -h, --help                       Show this message.\nError: invalid option: --foo") {
		t.Errorf("report = %q", got)
	}
	_, err = runCmd(t, e, "--cache", "--os")
	if got := reportOf(t, err); got != "Error: missing argument: --os" {
		t.Errorf("report = %q", got)
	}
}

func TestHelpFlagPrintsTheHelpToStdout(t *testing.T) {
	e, _ := dispatchEnv(t)
	got, err := runCmd(t, e, "--cache", "-h")
	if err != nil || !strings.HasPrefix(got, "Usage: brw --cache [options] [formula|cask ...]\n") {
		t.Errorf("--cache -h = %q, %v", got, err)
	}
	if !strings.Contains(got, "      --os                         Show cache file for the given operating\n"+
		"                                   system. (Pass all to show cache files for\n"+
		"                                   all operating systems.)\n") {
		t.Errorf("--cache -h wraps differently:\n%s", got)
	}
	if !strings.Contains(got, "  -s, --build-from-source          Show the cache file used when building from\n") {
		t.Errorf("--cache -h lists the short flag differently:\n%s", got)
	}
}

func TestCaskroomOfCasks(t *testing.T) {
	e, prefix := dispatchEnv(t)
	if got, err := runCmd(t, e, "--caskroom", "slack"); err != nil || got != prefix+"/Caskroom/slack\n" {
		t.Errorf("--caskroom slack = %q, %v", got, err)
	}
	_, err := runCmd(t, e, "--caskroom", "nonexistentzz")
	if got := reportOf(t, err); got != "Error: Cask 'nonexistentzz' is unavailable: No Cask with this name exists." {
		t.Errorf("report = %q", got)
	}
}

func cacheFile(cache, url, name string) string {
	sum := sha256.Sum256([]byte(url))
	return filepath.Join(cache, "downloads", hex.EncodeToString(sum[:])+"--"+name) + "\n"
}

func TestCacheOfFormulaeAndCasks(t *testing.T) {
	e, _ := dispatchEnv(t)
	cache := os.Getenv("HOMEBREW_CACHE")
	const bottleURL = "https://ghcr.io/v2/homebrew/core/jq/blobs/sha256:ca67c64d0aaf1e5472790ec2cc081ff7972316f27095d8a8aab81b3321247036"
	const sourceURL = "https://github.com/jqlang/jq/releases/download/jq-1.8.2/jq-1.8.2.tar.gz"
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"jq"}, cacheFile(cache, bottleURL, "jq--1.8.2.arm64_tahoe.bottle.1.tar.gz")},
		{[]string{"--formula", "--force-bottle", "jq"}, cacheFile(cache, bottleURL, "jq--1.8.2.arm64_tahoe.bottle.1.tar.gz")},
		{[]string{"-s", "jq"}, cacheFile(cache, sourceURL, "jq-1.8.2.tar.gz")},
		{[]string{"--build-from-source", "jq"}, cacheFile(cache, sourceURL, "jq-1.8.2.tar.gz")},
		{[]string{"--HEAD", "jq"}, filepath.Join(cache, "jq--git") + "\n"},
		{[]string{"slack"}, cacheFile(cache, "https://downloads.slack-edge.com/desktop-releases/mac/arm64/4.53.292/Slack-4.53.292-macOS.dmg", "Slack-4.53.292-macOS.dmg")},
		{[]string{"--cask", "slack"}, cacheFile(cache, "https://downloads.slack-edge.com/desktop-releases/mac/arm64/4.53.292/Slack-4.53.292-macOS.dmg", "Slack-4.53.292-macOS.dmg")},
	} {
		got, err := runCmd(t, e, "--cache", tt.args...)
		if err != nil || got != tt.want {
			t.Errorf("--cache %v = %q, %v, want %q", tt.args, got, err, tt.want)
		}
	}
}

func TestCacheErrors(t *testing.T) {
	e, _ := dispatchEnv(t)
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"nonexistentzz"}, `Error: No available formula with the name "nonexistentzz".`},
		{[]string{"--formula", "slack"}, `Error: No available formula with the name "slack".`},
		{[]string{"--cask", "jq"}, "Error: Cask 'jq' is unavailable: No Cask with this name exists."},
		{[]string{"fake/fake/foo"}, "Error: No available formula or cask with the name \"fake/fake/foo\".\n" +
			"This command requires the tap fake/fake.\nIf you trust this tap, tap it explicitly and then try again:\n  brw tap fake/fake"},
	} {
		_, err := runCmd(t, e, "--cache", tt.args...)
		if got := reportOf(t, err); got != tt.want {
			t.Errorf("--cache %v: report = %q, want %q", tt.args, got, tt.want)
		}
	}
	_, err := runCmd(t, e, "--cache", "--formula", "--cask", "jq")
	if got := reportOf(t, err); !strings.HasSuffix(got, "Error: Invalid usage: Options --formula and --cask are mutually exclusive.") {
		t.Errorf("report = %q", got)
	}
}

func TestCacheOfAnInstalledFormulaTheIndexLacksNeedsItsFormula(t *testing.T) {
	e, prefix := dispatchEnv(t)
	keg := filepath.Join(prefix, "Cellar", "gone", "1.0")
	for _, d := range []string{keg, filepath.Join(prefix, "opt")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(keg, filepath.Join(prefix, "opt", "gone")); err != nil {
		t.Fatal(err)
	}
	_, err := runCmd(t, e, "--cache", "gone")
	if err == nil || !strings.Contains(err.Error(), "gone is not in the index") {
		t.Errorf("--cache gone: err = %v", err)
	}
}

// The cases are from brew's own parse_basename spec.
func TestURLBasename(t *testing.T) {
	for url, want := range map[string]string{
		"https://example.com/foo.tar.gz":              "foo.tar.gz",
		"https://example.com/foo-1.0.tar.gz/download": "foo-1.0.tar.gz",
		"https://example.com/download.php?file=ignored&response-content-disposition=attachment;filename=\"real.tar.gz\"": "real.tar.gz",
		"https://example.com/download.php?file=foo-1.0.tar.gz":                                                           "foo-1.0.tar.gz",
		"file:///Users/me/git-repos/github.com/Homebrew/brew/naked_executable":                                           "naked_executable",
		"file:///tmp/foo.tar.gz": "foo.tar.gz",
		"https://example.com/":   "",
		"https://example.com/releases/2.1.332/darwin-arm64/claude": "claude",
		"https://example.com/app-1.2.dmg":                          "app-1.2.dmg",
	} {
		if got := parseBasename(url, true); got != want {
			t.Errorf("parseBasename(%q) = %q, want %q", url, got, want)
		}
	}
}

func TestCachePrefersTheSingleFileAlreadyCached(t *testing.T) {
	cache := t.TempDir()
	const url = "https://example.com/download"
	cached := cacheFile(cache, url, "Real-Name.zip")
	if err := os.MkdirAll(filepath.Dir(strings.TrimSpace(cached)), 0o755); err != nil {
		t.Fatal(err)
	}
	guess := func() string { return "download" }
	if got := downloadPath(cache, url, guess) + "\n"; got == cached {
		t.Fatalf("downloadPath guessed %q without a cached file", got)
	}
	if err := os.WriteFile(strings.TrimSpace(cached), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := downloadPath(cache, url, guess) + "\n"; got != cached {
		t.Errorf("downloadPath = %q, want the cached %q", got, cached)
	}
}

func TestResolveDownloadNameFollowsRedirectsAndContentDisposition(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/start", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/files/real-1.2.3.dmg?token=abc", http.StatusFound)
	})
	mux.HandleFunc("/files/", func(w http.ResponseWriter, r *http.Request) {})
	mux.HandleFunc("/named", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Disposition", `attachment; filename="App-9.zip"`)
	})
	mux.HandleFunc("/hop", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Disposition", `attachment; filename="Hop.pkg"`)
		http.Redirect(w, r, "/plain", http.StatusFound)
	})
	mux.HandleFunc("/plain", func(w http.ResponseWriter, r *http.Request) {})
	ts := httptest.NewServer(mux)
	defer ts.Close()
	for path, want := range map[string]string{
		"/start": "real-1.2.3.dmg", "/named": "App-9.zip", "/hop": "Hop.pkg", "/plain": "plain",
	} {
		if got := resolveDownloadName(context.Background(), ts.Client(), ts.URL+path); got != want {
			t.Errorf("resolveDownloadName(%s) = %q, want %q", path, got, want)
		}
	}
	ts.Close()
	if got := resolveDownloadName(context.Background(), ts.Client(), ts.URL+"/dead/app-1.0.zip"); got != "app-1.0.zip" {
		t.Errorf("an unreachable server = %q, want the URL's own name", got)
	}
}

func TestCacheWarnsWhenTheBottleTagIsUnavailable(t *testing.T) {
	e, _ := dispatchEnv(t)
	var stderr bytes.Buffer
	e.err = &stderr
	got, err := runCmd(t, e, "--cache", "--bottle-tag=arm64_ventura", "jq")
	if err != nil || got != "" || stderr.String() != "Warning: Bottle for tag :arm64_ventura is unavailable.\n" {
		t.Errorf("--cache --bottle-tag = %q, %q, %v", got, stderr.String(), err)
	}
}

func TestTapPath(t *testing.T) {
	for name, want := range map[string]string{
		"homebrew/core":          "/lib/Taps/homebrew/homebrew-core",
		"Homebrew/homebrew-cask": "/lib/Taps/homebrew/homebrew-cask",
		"a/linuxbrew-b":          "/lib/Taps/a/homebrew-b",
	} {
		if got, err := tapPath("/lib", name); err != nil || got != want {
			t.Errorf("tapPath(%q) = %q, %v, want %q", name, got, err, want)
		}
	}
	for _, name := range []string{"foo", "foo/", "/foo", "a/b/c", "-h"} {
		if _, err := tapPath("/lib", name); err == nil || err.Error() != "Invalid tap name: "+name {
			t.Errorf("tapPath(%q) err = %v", name, err)
		}
	}
}

func TestRepositoryOfTaps(t *testing.T) {
	e, prefix := dispatchEnv(t)
	got, err := runCmd(t, e, "--repository", "homebrew/core", "A/b")
	want := prefix + "/Library/Taps/homebrew/homebrew-core\n" + prefix + "/Library/Taps/a/homebrew-b\n"
	if err != nil || got != want {
		t.Errorf("--repository = %q, %v, want %q", got, err, want)
	}
	_, err = runCmd(t, e, "--repository", "foo")
	if got := reportOf(t, err); got != "Error: Invalid tap name: foo" {
		t.Errorf("report = %q", got)
	}
}

func TestVersionFlagReportsTheTapRevisions(t *testing.T) {
	e, prefix := dispatchEnv(t)
	core := filepath.Join(prefix, "Library/Taps/homebrew/homebrew-core")
	cask := filepath.Join(prefix, "Library/Taps/homebrew/homebrew-cask")
	for _, d := range []string{core, cask} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	e.sys = fakeSystem{outputs: map[string]string{
		"git -C " + core + " log -1 --format=%h %cd --date=short HEAD": "e84f4be 2026-11-26",
	}}
	got, err := runCmd(t, e, "--version")
	want := "brw dev\nHomebrew/homebrew-core (git revision e84f4be; last commit 2026-11-26)\nHomebrew/homebrew-cask (no Git repository)\n"
	if err != nil || !strings.HasSuffix(got, strings.TrimPrefix(want, "brw dev")) || !strings.HasPrefix(got, "brw ") {
		t.Errorf("--version = %q, %v", got, err)
	}
	if v, err := runCmd(t, e, "-v"); err != nil || v != got {
		t.Errorf("-v = %q, %v, want the --version output", v, err)
	}
}

func TestVersionFlagOmitsTapsThatAreNotCloned(t *testing.T) {
	e, _ := dispatchEnv(t)
	got, err := runCmd(t, e, "--version")
	if err != nil || strings.Count(got, "\n") != 1 {
		t.Errorf("--version = %q, %v", got, err)
	}
	t.Setenv("HOMEBREW_NO_INSTALL_FROM_API", "1")
	got, err = runCmd(t, e, "--version")
	if err != nil || !strings.HasSuffix(got, "Homebrew/homebrew-core N/A\n") {
		t.Errorf("--version without the API = %q, %v", got, err)
	}
}
