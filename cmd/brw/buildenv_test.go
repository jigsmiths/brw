package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// buildEnvFixture is a prefix with brew's compiler shims and a CLT with an SDK for macOS 26.
func buildEnvFixture(t *testing.T) (e *env, prefix, sdk string) {
	t.Helper()
	e, prefix = dispatchEnv(t)
	clt := t.TempDir()
	old := cltPath
	cltPath = clt
	t.Cleanup(func() { cltPath = old })
	sdk = filepath.Join(clt, "SDKs", "MacOSX26.sdk")
	for _, d := range []string{
		filepath.Join(clt, "usr", "bin"),
		filepath.Join(sdk, openGLFrameworks, "Headers"),
		filepath.Join(sdk, openGLFrameworks, "Libraries"),
		filepath.Join(prefix, "Library", superenvShims, "bin"),
		filepath.Join(prefix, "Library", "Homebrew", "os", "mac", "pkgconfig", "26"),
		filepath.Join(prefix, "share", "aclocal"),
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	brewedGit := filepath.Join(prefix, "opt", "git", "bin", "git")
	e.sys = fakeSystem{cpus: 8, outputs: map[string]string{
		"/usr/bin/xcode-select -p":                       clt,
		brewedGit + " --version":                         "git version 2.56.1",
		filepath.Join(clt, "usr/bin/git") + " --version": "git version 2.50.1 (Apple Git-155)",
	}}
	return e, prefix, sdk
}

func realPath(t *testing.T, p string) string {
	t.Helper()
	real, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatal(err)
	}
	return real
}

func TestEnvPlainListsTheSuperenvVariables(t *testing.T) {
	e, prefix, sdk := buildEnvFixture(t)
	t.Setenv("HOMEBREW_MAKE_JOBS", "")
	t.Setenv("MAKEFLAGS", "")
	for _, k := range passThroughEnv {
		t.Setenv(k, "")
	}
	got, err := runCmd(t, e, "--env", "--plain")
	if err != nil {
		t.Fatal(err)
	}
	shims := realPath(t, filepath.Join(prefix, "Library", superenvShims, "bin"))
	want := []string{
		"HOMEBREW_CC: clang",
		"MAKEFLAGS: -j8",
		"CMAKE_PREFIX_PATH: " + filepath.Dir(shims) + ":" + prefix,
		"CMAKE_INCLUDE_PATH: " + sdk + "/" + openGLFrameworks + "/Headers",
		"CMAKE_LIBRARY_PATH: " + sdk + "/" + openGLFrameworks + "/Libraries",
		"PKG_CONFIG_LIBDIR: " + existingPaths("/usr/lib/pkgconfig", prefix+"/Library/Homebrew/os/mac/pkgconfig/26"),
		"HOMEBREW_MAKE_JOBS: 8",
		"HOMEBREW_GIT: " + prefix + "/opt/git/bin/git",
		"HOMEBREW_SDKROOT: " + sdk,
		"ACLOCAL_PATH: " + prefix + "/share/aclocal",
		"PATH: " + existingPaths(shims, "/usr/bin", "/bin", "/usr/sbin", "/sbin"),
	}
	if got != strings.Join(want, "\n")+"\n" {
		t.Errorf("--env --plain =\n%s\nwant\n%s", got, strings.Join(want, "\n"))
	}
}

func TestEnvFormatsForTheShell(t *testing.T) {
	e, _, _ := buildEnvFixture(t)
	t.Setenv("HOMEBREW_MAKE_JOBS", "")
	t.Setenv("MAKEFLAGS", "")
	piped, err := runCmd(t, e, "--env")
	if err != nil || !strings.HasPrefix(piped, "export CC=clang\nexport CXX=clang++\nexport OBJC=clang\nexport OBJCXX=clang++\nexport HOMEBREW_CC=clang\n") {
		t.Errorf("--env piped = %q, %v", piped, err)
	}
	fish, err := runCmd(t, e, "--env", "--shell=fish")
	if err != nil || !strings.HasPrefix(fish, "set -gx CC clang\n") {
		t.Errorf("--env --shell=fish = %q, %v", fish, err)
	}
	e.tty = true
	plain, err := runCmd(t, e, "--env")
	if err != nil || !strings.HasPrefix(plain, "HOMEBREW_CC: clang\nMAKEFLAGS: -j8\n") {
		t.Errorf("--env on a terminal = %q, %v", plain, err)
	}
	unknown, err := runCmd(t, e, "--env", "--shell=nushell")
	if err != nil || unknown != plain {
		t.Errorf("--env --shell=nushell = %q, %v, want the plain list", unknown, err)
	}
}

func TestEnvShellAutoUsesTheParentThenTheLoginShell(t *testing.T) {
	e, _, _ := buildEnvFixture(t)
	t.Setenv("SHELL", "/bin/zsh")
	sys := e.sys.(fakeSystem)
	sys.parent = "fish"
	e.sys = sys
	if got, err := runCmd(t, e, "--env", "--shell=auto"); err != nil || !strings.HasPrefix(got, "set -gx CC clang\n") {
		t.Errorf("parent fish = %q, %v", got, err)
	}
	sys.parent = "login"
	e.sys = sys
	if got, err := runCmd(t, e, "--env", "--shell=auto"); err != nil || !strings.HasPrefix(got, "export CC=clang\n") {
		t.Errorf("login shell zsh = %q, %v", got, err)
	}
}

func TestEnvHonoursMakeJobsAndProxyVariables(t *testing.T) {
	e, _, _ := buildEnvFixture(t)
	t.Setenv("HOMEBREW_MAKE_JOBS", "3")
	t.Setenv("MAKEFLAGS", "")
	t.Setenv("https_proxy", "http://proxy:8080")
	got, err := runCmd(t, e, "--env", "--plain")
	if err != nil || !strings.Contains(got, "MAKEFLAGS: -j3\n") || !strings.Contains(got, "HOMEBREW_MAKE_JOBS: 3\n") ||
		!strings.Contains(got, "https_proxy: http://proxy:8080\n") {
		t.Errorf("--env --plain = %q, %v", got, err)
	}
	t.Setenv("MAKEFLAGS", "-j1 -O")
	if got, err := runCmd(t, e, "--env", "--plain"); err != nil || !strings.Contains(got, "MAKEFLAGS: -j1 -O\n") {
		t.Errorf("--env --plain with MAKEFLAGS = %q, %v", got, err)
	}
}

func TestEnvRefusesWhatItCannotReport(t *testing.T) {
	e, _, _ := buildEnvFixture(t)
	t.Setenv("HOMEBREW_CC", "gcc-13")
	_, err := runCmd(t, e, "--env", "--plain")
	if got := reportOf(t, err); got != "Error: brw --env only supports the clang compiler" {
		t.Errorf("report = %q", got)
	}
	t.Setenv("HOMEBREW_CC", "")
	_, err = runCmd(t, e, "--env", "jq")
	if got := reportOf(t, err); got != "Error: brw --env does not support formula arguments" {
		t.Errorf("report = %q", got)
	}
	_, err = runCmd(t, e, "--env", "nonexistentzz")
	if got := reportOf(t, err); got != `Error: No available formula with the name "nonexistentzz".` {
		t.Errorf("report = %q", got)
	}
}

func TestExportValue(t *testing.T) {
	for _, tt := range []struct {
		shell shellKind
		want  string
	}{
		{shellBash, "export K=a\\ b\\'c"},
		{shellZsh, "export K=a\\ b\\'c"},
		{shellSh, "export K=a\\ b\\'c"},
		{shellKsh, "export K=a\\ b\\'c"},
		{shellFish, "set -gx K a\\ b\\'c"},
		{shellPwsh, "$env:K = 'a b''c'"},
		{shellRc, "K=('a b''c')"},
		{shellCsh, "setenv K a\\ b\\'c;"},
		{shellTcsh, "setenv K a\\ b\\'c;"},
	} {
		if got := exportValue("K", "a b'c", tt.shell); got != tt.want {
			t.Errorf("exportValue(%s) = %q, want %q", tt.shell, got, tt.want)
		}
	}
}

func TestShellFromPath(t *testing.T) {
	for path, want := range map[string]shellKind{
		"/bin/zsh": shellZsh, "zsh-5.9": shellZsh, "-zsh": shellNone, "fish": shellFish, "/usr/bin/pwsh": shellPwsh,
		"nushell": shellNone, "": shellNone, "tcsh": shellTcsh, "ksh93": shellNone,
	} {
		if got := shellFromPath(path); got != want {
			t.Errorf("shellFromPath(%q) = %q, want %q", path, got, want)
		}
	}
}

func TestSelectGitPrefersTheNewest(t *testing.T) {
	e, prefix, _ := buildEnvFixture(t)
	loc := e.locations()
	if got := e.selectGit(loc); got != prefix+"/opt/git/bin/git" {
		t.Errorf("selectGit = %q, want the brewed git", got)
	}
	sys := e.sys.(fakeSystem)
	sys.outputs[prefix+"/opt/git/bin/git --version"] = "git version 2.20.0"
	if got := e.selectGit(loc); !strings.HasSuffix(got, "/usr/bin/git") {
		t.Errorf("selectGit with an old brewed git = %q, want the system git", got)
	}
	delete(sys.outputs, "/usr/bin/xcode-select -p")
	if got := e.selectGit(loc); got != "/usr/bin/false" {
		t.Errorf("selectGit with no usable git = %q", got)
	}
}
