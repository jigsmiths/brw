package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jigsmiths/brw/internal/api"
	"github.com/jigsmiths/brw/internal/api/apitest"
	"github.com/jigsmiths/brw/internal/cellar"
	"github.com/jigsmiths/brw/internal/install/installtest"
	"github.com/jigsmiths/brw/internal/platform"
	"github.com/jigsmiths/brw/internal/sudo"
)

var mac = platform.Host{OS: "darwin", MacVersion: "26.0", Arch: "arm64"}

type store struct {
	t        *testing.T
	reg      *installtest.Registry
	formulae []map[string]any
	casks    []map[string]any
}

func (s *store) appCask(token string) {
	s.t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, f := range []struct{ name, body string }{{"App.app/Contents/Info.plist", "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<plist version=\"1.0\"><dict/></plist>\n"}, {"tool", "#!/bin/sh\n"}} {
		_ = tw.WriteHeader(&tar.Header{Name: f.name, Mode: 0o755, Size: int64(len(f.body)), Typeflag: tar.TypeReg})
		_, _ = tw.Write([]byte(f.body))
	}
	_ = tw.Close()
	_ = gz.Close()
	body := buf.Bytes()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(body) }))
	s.t.Cleanup(ts.Close)
	sum := sha256.Sum256(body)
	s.casks = append(s.casks, map[string]any{
		"token": token, "full_token": token, "tap": "homebrew/cask", "name": []string{"App"}, "version": "1.0",
		"url": ts.URL + "/App-1.0.tar.gz", "sha256": hex.EncodeToString(sum[:]),
		"artifacts":  []any{map[string]any{"app": []string{"App.app"}}, map[string]any{"binary": []string{"tool"}}},
		"depends_on": map[string]any{},
	})
}

func (s *store) pkgCask(token string) {
	s.t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	_ = tw.WriteHeader(&tar.Header{Name: "P.pkg", Mode: 0o644, Size: 3, Typeflag: tar.TypeReg})
	_, _ = tw.Write([]byte("pkg"))
	_ = tw.Close()
	_ = gz.Close()
	body := buf.Bytes()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(body) }))
	s.t.Cleanup(ts.Close)
	sum := sha256.Sum256(body)
	s.casks = append(s.casks, map[string]any{
		"token": token, "full_token": token, "tap": "homebrew/cask", "name": []string{"Pkg"}, "version": "1.0",
		"url": ts.URL + "/P-1.0.tar.gz", "sha256": hex.EncodeToString(sum[:]),
		"artifacts":  []any{map[string]any{"pkg": []string{"P.pkg"}}},
		"depends_on": map[string]any{},
	})
}

func (s *store) formula(b installtest.Bottle, deps []string, extra map[string]any) {
	s.t.Helper()
	file := s.reg.Add(b, ":any")
	m := map[string]any{
		"name": b.Name, "full_name": b.Name, "tap": "homebrew/core", "desc": b.Name + " description",
		"versions": map[string]any{"stable": b.Version}, "dependencies": deps, "aliases": []string{},
		"bottle": map[string]any{"stable": map[string]any{"rebuild": 0, "files": map[string]any{
			"arm64_tahoe": map[string]any{"cellar": file.Cellar, "url": file.URL, "sha256": file.SHA256},
		}}},
	}
	maps.Copy(m, extra)
	s.formulae = append(s.formulae, m)
}

func (s *store) env() (*env, string) {
	s.t.Helper()
	body, err := json.Marshal(s.formulae)
	if err != nil {
		s.t.Fatal(err)
	}
	casks, err := json.Marshal(append([]map[string]any{}, s.casks...))
	if err != nil {
		s.t.Fatal(err)
	}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/cask" {
			_, _ = w.Write(apitest.Listing(apitest.Shared(), casks))
			return
		}
		_, _ = w.Write(apitest.Listing(apitest.Shared(), body))
	}))
	s.t.Cleanup(ts.Close)
	client := &api.Client{Key: &apitest.Shared().PublicKey, URL: ts.URL, CaskURL: ts.URL + "/cask", CacheDir: s.t.TempDir()}
	return &env{host: mac, client: client, err: &bytes.Buffer{}}, s.t.TempDir()
}

func newStore(t *testing.T) *store { return &store{t: t, reg: installtest.NewRegistry(t)} }

func file(name, body string, mode int64) installtest.File {
	return installtest.File{Name: name, Body: body, Mode: mode}
}

func jqBottle() installtest.Bottle {
	return installtest.Bottle{Name: "jq", Version: "1.0", Files: []installtest.File{
		file("bin/jq", "#!/bin/sh\n", 0o755),
		file("lib/pkgconfig/jq.pc", "prefix=@@HOMEBREW_PREFIX@@\n", 0),
	}, Changed: []string{"lib/pkgconfig/jq.pc"}}
}

func exists(t *testing.T, prefix, rel string) bool {
	t.Helper()
	_, err := os.Lstat(filepath.Join(prefix, rel))
	return err == nil
}

func TestInstall(t *testing.T) {
	s := newStore(t)
	s.formula(jqBottle(), nil, nil)
	e, prefix := s.env()
	out, err := runCmd(t, e, "install", "-prefix", prefix, "jq")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"==> Fetching downloads for: jq\n", "==> Pouring jq 1.0\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("output is missing %q:\n%s", want, out)
		}
	}
	if got, _ := os.Readlink(filepath.Join(prefix, "bin/jq")); got != "../Cellar/jq/1.0/bin/jq" {
		t.Errorf("bin/jq -> %q", got)
	}
	if b, _ := os.ReadFile(filepath.Join(prefix, "Cellar/jq/1.0/lib/pkgconfig/jq.pc")); string(b) != "prefix="+prefix+"\n" {
		t.Errorf("pkgconfig file = %q", b)
	}
	kegs, err := cellar.Prefix(prefix).Kegs()
	if err != nil || len(kegs) != 1 || kegs[0].Receipt == nil || !kegs[0].Receipt.InstalledOnRequest {
		t.Errorf("kegs = %+v, %v", kegs, err)
	}

	out, err = runCmd(t, e, "install", "-prefix", prefix, "jq")
	if err != nil || strings.Contains(out, "Pouring") {
		t.Errorf("second install: %q, %v", out, err)
	}
	if w := e.err.(*bytes.Buffer).String(); !strings.Contains(w, "jq is already installed") {
		t.Errorf("stderr = %q", w)
	}
}

func TestInstallBringsDependenciesFirst(t *testing.T) {
	s := newStore(t)
	s.formula(installtest.Bottle{Name: "libx", Version: "2.0", Files: []installtest.File{file("lib/libx.a", "x", 0)}}, nil, nil)
	s.formula(installtest.Bottle{Name: "app", Version: "1.0", Files: []installtest.File{file("bin/app", "app", 0o755)}, Deps: []string{"libx"}}, []string{"libx"}, nil)
	e, prefix := s.env()
	out, err := runCmd(t, e, "install", "-prefix", prefix, "app")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Index(out, "Pouring libx") > strings.Index(out, "Pouring app") || !strings.Contains(out, "Pouring libx") {
		t.Errorf("order:\n%s", out)
	}
	kegs, _ := cellar.Prefix(prefix).Kegs()
	requested := map[string]bool{}
	for _, k := range kegs {
		requested[k.Name] = k.Receipt.InstalledOnRequest
	}
	if len(requested) != 2 || requested["libx"] || !requested["app"] {
		t.Errorf("on request = %v: only the named formula is", requested)
	}
}

func TestInstallDryRunChangesNothing(t *testing.T) {
	s := newStore(t)
	s.formula(installtest.Bottle{Name: "libx", Version: "2.0", Files: []installtest.File{file("lib/libx.a", "x", 0)}}, nil, nil)
	s.formula(installtest.Bottle{Name: "app", Version: "1.0", Files: []installtest.File{file("bin/app", "app", 0o755)}}, []string{"libx"}, nil)
	e, prefix := s.env()
	out, err := runCmd(t, e, "install", "--dry-run", "-prefix", prefix, "app")
	if err != nil {
		t.Fatal(err)
	}
	if want := "==> Would install 2 formulae:\nlibx 2.0\napp 1.0\n"; out != want {
		t.Errorf("output = %q, want %q", out, want)
	}
	entries, _ := os.ReadDir(prefix)
	if len(entries) != 0 {
		t.Errorf("a dry run wrote %v", entries)
	}
	if n := s.reg.ManifestRequests(); n != 0 {
		t.Errorf("a dry run asked the registry %d times", n)
	}
}

func TestInstallInstallsWhatItCanAndExplainsWhatItRefuses(t *testing.T) {
	s := newStore(t)
	s.formula(jqBottle(), nil, nil)
	s.formula(installtest.Bottle{Name: "pi", Version: "1.0"}, nil, map[string]any{"post_install_steps": []any{map[string]any{"type": "made_up_step"}}})
	s.formula(installtest.Bottle{Name: "old", Version: "1.0"}, nil, map[string]any{"disabled": true})
	e, prefix := s.env()
	_, err := runCmd(t, e, "install", "-prefix", prefix, "jq", "pi", "old")
	if err == nil || !strings.Contains(err.Error(), "2 formulae cannot be installed") {
		t.Fatalf("error = %v, want one that counts the refused formulae", err)
	}
	stderr := e.err.(*bytes.Buffer).String()
	for _, want := range []string{"pi:", "made_up_step", "old:", "disabled"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr does not mention %q: %s", want, stderr)
		}
	}
	if !exists(t, prefix, "Cellar/jq/1.0") {
		t.Error("jq should be installed although the others were refused")
	}
	if _, err := runCmd(t, e, "install", "-prefix", prefix, "nosuchformula"); err == nil {
		t.Error("an unknown formula should fail")
	}
	if _, err := runCmd(t, e, "install", "-prefix", prefix); err == nil {
		t.Error("install needs a formula")
	}
}

func TestInstallFormulaAndCaskTogether(t *testing.T) {
	s := newStore(t)
	s.formula(jqBottle(), nil, nil)
	s.appCask("app")
	e, prefix := s.env()
	apps := t.TempDir()
	out, err := runCmd(t, e, "install", "-prefix", prefix, "--appdir", apps, "jq", "app")
	if err != nil {
		t.Fatalf("%v\n%s\n%s", err, out, e.err)
	}
	for _, want := range []string{"==> Pouring jq 1.0\n", "==> Installing Cask app\n", "==> Moving App 'App.app' to '" + filepath.Join(apps, "App.app") + "'\n", "app was successfully installed!\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("output is missing %q:\n%s", want, out)
		}
	}
	if !exists(t, prefix, "Cellar/jq/1.0") || !exists(t, apps, "App.app/Contents/Info.plist") || !exists(t, prefix, "bin/tool") {
		t.Error("jq, App.app and bin/tool should all be installed")
	}
	if got, _ := os.Readlink(filepath.Join(prefix, "Caskroom/app/1.0/App.app")); got != filepath.Join(apps, "App.app") {
		t.Errorf("Caskroom link -> %q", got)
	}

	e.err = &bytes.Buffer{}
	out, err = runCmd(t, e, "install", "-prefix", prefix, "--appdir", apps, "app")
	if err != nil || strings.Contains(out, "Installing") {
		t.Errorf("second install: %q, %v", out, err)
	}
	if w := e.err.(*bytes.Buffer).String(); w != "Warning: Not upgrading app, the latest version is already installed\n" {
		t.Errorf("stderr = %q", w)
	}
}

func TestInstallCaskAdopt(t *testing.T) {
	s := newStore(t)
	s.appCask("app")
	e, prefix := s.env()
	e.sudoRun = func(_ context.Context, c sudo.Command) (sudo.Result, error) {
		if c.Exe != "/usr/bin/plutil" {
			return sudo.Result{}, nil
		}
		b, err := os.ReadFile(c.Args[len(c.Args)-1])
		return sudo.Result{Stdout: string(b)}, err
	}
	apps := t.TempDir()
	if _, err := runCmd(t, e, "install", "-prefix", prefix, "--appdir", apps, "app"); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(prefix, "Caskroom/app")); err != nil {
		t.Fatal(err)
	}
	if _, err := runCmd(t, e, "install", "-prefix", prefix, "--appdir", apps, "app"); err == nil {
		t.Error("installed over an existing app without --adopt")
	}
	out, err := runCmd(t, e, "install", "-prefix", prefix, "--appdir", apps, "--adopt", "app")
	if err != nil {
		t.Fatalf("%v\n%s\n%s", err, out, e.err)
	}
	if want := "==> Adopting existing App at '" + filepath.Join(apps, "App.app") + "'\n"; !strings.Contains(out, want) {
		t.Errorf("output is missing %q:\n%s", want, out)
	}
	if got, _ := os.Readlink(filepath.Join(prefix, "Caskroom/app/1.0/App.app")); got != filepath.Join(apps, "App.app") {
		t.Errorf("Caskroom link -> %q", got)
	}
}

func TestInstallCaskDryRunChangesNothing(t *testing.T) {
	s := newStore(t)
	s.appCask("app")
	e, prefix := s.env()
	apps := filepath.Join(t.TempDir(), "Apps")
	out, err := runCmd(t, e, "install", "-n", "-prefix", prefix, "--appdir", apps, "app")
	if err != nil || out != "==> Would install 1 cask:\napp 1.0\n" {
		t.Errorf("out = %q, %v", out, err)
	}
	if entries, _ := os.ReadDir(prefix); len(entries) != 0 {
		t.Errorf("a dry run wrote %v", entries)
	}
	if exists(t, filepath.Dir(apps), "Apps") || exists(t, e.client.CacheDir, "cask-downloads") {
		t.Error("a dry run made the app folder or downloaded")
	}
}

func TestInstallNamesThatAreNeither(t *testing.T) {
	s := newStore(t)
	s.formula(jqBottle(), nil, nil)
	s.formula(installtest.Bottle{Name: "nosuchthing-tools", Version: "1.0"}, nil, nil)
	s.appCask("nosuchthing-app")
	e, prefix := s.env()
	run := func(args ...string) jsonRun {
		e.err = &bytes.Buffer{}
		return runJSON(t, e, "install", append([]string{"-prefix", prefix}, args...)...)
	}

	const searched = "==> Searching for similarly named formulae and casks...\n"
	const formulae = "==> Formulae\nnosuchthing-tools\n\nTo install nosuchthing-tools, run:\n  brw install nosuchthing-tools\n"
	const casks = "==> Casks\nnosuchthing-app\n\nTo install nosuchthing-app, run:\n  brw install --cask nosuchthing-app\n"
	const warning = "Warning: No available formula with the name \"nosuchthing\". Did you mean nosuchthing-tools?\n"

	// brew stops at the first unknown name: it warns once, searches once and installs nothing.
	got := run("jq", "nosuchthing", "nosuchthing2")
	if want := searched + formulae + "\n" + casks; got.status != 1 || got.stdout != want || got.stderr != warning {
		t.Errorf("status %d\nstdout %q\nstderr %q\nwant stdout %q\nwant stderr %q", got.status, got.stdout, got.stderr, want, warning)
	}
	if exists(t, prefix, "Cellar/jq") {
		t.Error("jq was installed although a name was unavailable")
	}

	cases := []struct {
		args           []string
		stdout, stderr string
	}{
		{[]string{"NoSuchThing"}, searched + formulae + "\n" + casks, warning},
		{[]string{"--formula", "nosuchthing"}, "==> Searching for similarly named formulae...\n" + formulae, warning},
		{[]string{"--cask", "nosuchthing"}, "==> Searching for similarly named casks...\n" + casks,
			"Warning: Cask 'nosuchthing' is unavailable: No Cask with this name exists.\n"},
		{[]string{"zzqqxx"}, searched, "Warning: No available formula with the name \"zzqqxx\".\nError: No formulae or casks found for zzqqxx.\n"},
		{[]string{"--formula", "zzqqxx"}, "==> Searching for similarly named formulae...\n",
			"Warning: No available formula with the name \"zzqqxx\".\nError: No formulae found for zzqqxx.\n"},
		{[]string{"--cask", "zzqqxx"}, "==> Searching for similarly named casks...\n",
			"Warning: Cask 'zzqqxx' is unavailable: No Cask with this name exists.\nError: No casks found for zzqqxx.\n"},
		{[]string{"homebrew/core/nosuchthing"}, "", "Warning: No available formula or cask with the name \"homebrew/core/nosuchthing\".\n"},
		{[]string{"updog"}, "", "Error: What's updog?\n"},
	}
	for _, c := range cases {
		if got := run(c.args...); got.status != 1 || got.stdout != c.stdout || got.stderr != c.stderr {
			t.Errorf("install %v: status %d\nstdout %q\nstderr %q\nwant stdout %q\nwant stderr %q", c.args, got.status, got.stdout, got.stderr, c.stdout, c.stderr)
		}
	}
	if _, err := runCmd(t, e, "install", "-prefix", prefix, "--formula", "--cask", "jq"); err == nil {
		t.Error("--formula with --cask accepted")
	}
}

func TestInstallCaskFlagPicksTheCask(t *testing.T) {
	s := newStore(t)
	s.formula(jqBottle(), nil, nil)
	s.appCask("jq")
	e, prefix := s.env()
	apps := t.TempDir()
	if _, err := runCmd(t, e, "install", "-prefix", prefix, "--appdir", apps, "--cask", "jq"); err != nil {
		t.Fatal(err)
	}
	if exists(t, prefix, "Cellar/jq") || !exists(t, prefix, "Caskroom/jq/1.0") {
		t.Error("--cask should install the cask, not the formula")
	}
	for _, d := range []string{"Cellar", "Frameworks", "include", "lib", "opt", "sbin", "share", "var/homebrew/linked"} {
		if !exists(t, prefix, d) {
			t.Errorf("%s is missing", d)
		}
	}
}

func TestInstallLinkConflictIsReportedAndFails(t *testing.T) {
	s := newStore(t)
	s.formula(jqBottle(), nil, nil)
	e, prefix := s.env()
	if err := os.MkdirAll(filepath.Join(prefix, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(prefix, "bin/jq"), []byte("mine"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := runCmd(t, e, "install", "-prefix", prefix, "jq")
	if err == nil || !strings.Contains(err.Error(), "not linked") {
		t.Errorf("error = %v, want one that says the keg was not linked", err)
	}
	if !exists(t, prefix, "Cellar/jq/1.0/bin/jq") {
		t.Error("the keg should be poured")
	}
	if w := e.err.(*bytes.Buffer).String(); !strings.Contains(w, "bin/jq") {
		t.Errorf("stderr does not name the conflict: %q", w)
	}
}

func TestInstallPrintsCaveatsAndKegOnlyNotice(t *testing.T) {
	s := newStore(t)
	s.formula(installtest.Bottle{Name: "ko", Version: "1.0", Files: []installtest.File{file("lib/libko.a", "k", 0)}}, nil,
		map[string]any{"keg_only": true, "caveats": "Look in $HOMEBREW_PREFIX/etc/ko.\n"})
	e, prefix := s.env()
	out, err := runCmd(t, e, "install", "-prefix", prefix, "ko")
	if err != nil {
		t.Fatal(err)
	}
	want := "==> Caveats\n==> ko\nLook in " + prefix + "/etc/ko.\n\nko is keg-only, which means it was not symlinked into " + prefix + "\n"
	if !strings.Contains(out, want) {
		t.Errorf("caveats should hold the formula's text, a blank line, then the keg-only notice:\n%s", out)
	}
	if exists(t, prefix, "lib/libko.a") || !exists(t, prefix, "opt/ko") {
		t.Error("a keg-only formula should only have its opt link")
	}
}

func TestInstallWritesNothingOutsideThePrefixAndTheCaches(t *testing.T) {
	s := newStore(t)
	s.formula(jqBottle(), nil, nil)
	e, prefix := s.env()
	cache := e.client.CacheDir
	if _, err := runCmd(t, e, "install", "-prefix", prefix, "jq"); err != nil {
		t.Fatal(err)
	}
	if !exists(t, cache, "downloads") {
		t.Error("bottles should be cached next to the formula list")
	}
}

func TestInstallRunsPostInstallAndReportsFailures(t *testing.T) {
	s := newStore(t)
	s.formula(installtest.Bottle{Name: "ok", Version: "1.0", Files: []installtest.File{file("bin/ok", "o", 0o755)}}, nil,
		map[string]any{"post_install_steps": []any{map[string]any{"type": "mkdir_p", "path": map[string]any{"base": "var", "path": "lib/ok"}}}})
	s.formula(installtest.Bottle{Name: "bad", Version: "1.0", Files: []installtest.File{file("bin/bad", "b", 0o755)}}, nil,
		map[string]any{"post_install_steps": []any{map[string]any{"type": "run", "command": map[string]any{"path": "false"}}}})
	e, prefix := s.env()
	_, err := runCmd(t, e, "install", "-prefix", prefix, "ok", "bad")
	if err == nil || !strings.Contains(err.Error(), "post_install") {
		t.Errorf("error = %v, want one about post_install", err)
	}
	if !exists(t, prefix, "var/lib/ok") || !exists(t, prefix, "Cellar/bad/1.0") {
		t.Error("the steps that can run should run, and a failing formula stays installed")
	}
	if w := e.err.(*bytes.Buffer).String(); !strings.Contains(w, "bad") || !strings.Contains(w, "post_install") {
		t.Errorf("stderr = %q", w)
	}
}

func TestSBOMCreatorNamesBrwWithItsVersionOrCommit(t *testing.T) {
	const base = "Tool: https://github.com/jigsmiths/brw"
	for _, tt := range []struct{ version, revision, want string }{
		{"v0.3.1", "abcdef1234567", base + "@v0.3.1"},
		{"(devel)", "abcdef1234567", base + "@abcdef1"},
		{"", "abcdef1234567", base + "@abcdef1"},
		{"(devel)", "abc", base},
		{"", "", base},
	} {
		if got := sbomCreatorFor(tt.version, tt.revision); got != tt.want {
			t.Errorf("sbomCreatorFor(%q, %q) = %q, want %q", tt.version, tt.revision, got, tt.want)
		}
	}
	if got := sbomCreator(); !strings.HasPrefix(got, base) {
		t.Errorf("sbomCreator() = %q", got)
	}
}

func TestInstallWritesBrwIntoTheSBOM(t *testing.T) {
	s := newStore(t)
	sbom := `{"creationInfo":{"created":"2026-10-01T00:00:00Z","creators":["Tool: https://github.com/Homebrew/brew"]},"packages":[]}`
	s.formula(installtest.Bottle{Name: "app", Version: "1.0", Files: []installtest.File{file("bin/app", "app", 0o755), file("sbom.spdx.json", sbom, 0)}}, nil, nil)
	e, prefix := s.env()
	if _, err := runCmd(t, e, "install", "-prefix", prefix, "app"); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(prefix, "Cellar/app/1.0/sbom.spdx.json"))
	if err != nil || !strings.Contains(string(b), "Tool: https://github.com/jigsmiths/brw") || strings.Contains(string(b), "2026-10-01") {
		t.Errorf("the SBOM = %s, %v", b, err)
	}
}
