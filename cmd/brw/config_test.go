package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jigsmiths/brw/internal/cellar"
)

func TestShellenvPerShell(t *testing.T) {
	e, prefix := dispatchEnv(t)
	t.Setenv("PATH", "/usr/bin:/bin")
	posix := []string{
		`export HOMEBREW_PREFIX="` + prefix + `";`,
		`export HOMEBREW_CELLAR="` + prefix + `/Cellar";`,
		`export HOMEBREW_REPOSITORY="` + prefix + `";`,
		`export PATH="` + prefix + `/bin:` + prefix + `/sbin${PATH+:$PATH}";`,
		`[ -z "${MANPATH-}" ] || { export MANPATH="${MANPATH%"${MANPATH##*[!:]}"}"; export MANPATH=":${MANPATH#"${MANPATH%%[!:]*}"}"; };`,
		`export INFOPATH="` + prefix + `/share/info:${INFOPATH:-}";`,
	}
	zsh := slicesInsert(posix, 3, `fpath[1,0]="`+prefix+`/share/zsh/site-functions";`, `export FPATH;`)
	for name, want := range map[string][]string{
		"bash": posix, "sh": posix, "unknown-shell": posix, "--foo": posix, "zsh": zsh, "-zsh": zsh,
	} {
		got, err := runCmd(t, e, "shellenv", name)
		if err != nil || got != strings.Join(want, "\n")+"\n" {
			t.Errorf("shellenv %s = %q, %v", name, got, err)
		}
	}
	fish, _ := runCmd(t, e, "shellenv", "fish")
	if !strings.HasPrefix(fish, `set --global --export HOMEBREW_PREFIX "`+prefix+"\";\n") ||
		!strings.Contains(fish, `fish_add_path --global --move --path "`+prefix+`/bin" "`+prefix+`/sbin";`) ||
		!strings.HasSuffix(fish, `set --global --export INFOPATH "`+prefix+`/share/info" $INFOPATH;`+"\n") {
		t.Errorf("shellenv fish = %q", fish)
	}
	for _, shell := range []string{"csh", "tcsh", "-csh", "-tcsh"} {
		csh, _ := runCmd(t, e, "shellenv", shell)
		if !strings.HasPrefix(csh, "setenv HOMEBREW_PREFIX "+prefix+";\nsetenv HOMEBREW_CELLAR "+prefix+"/Cellar;\n") ||
			!strings.Contains(csh, `setenv PATH "`+prefix+`/bin:`+prefix+`/sbin:$PATH";`) ||
			!strings.HasSuffix(csh, `setenv INFOPATH "`+prefix+`/share/info:${INFOPATH}";`+"\n") {
			t.Errorf("shellenv %s = %q", shell, csh)
		}
	}
	for _, shell := range []string{"pwsh", "-pwsh", "pwsh-preview", "-pwsh-preview"} {
		pwsh, _ := runCmd(t, e, "shellenv", shell)
		if !strings.HasPrefix(pwsh, "[System.Environment]::SetEnvironmentVariable('HOMEBREW_PREFIX','"+prefix+"',[System.EnvironmentVariableTarget]::Process)\n") ||
			!strings.Contains(pwsh, `$('`+prefix+`/bin:`+prefix+`/sbin:'+$ENV:PATH)`) {
			t.Errorf("shellenv %s = %q", shell, pwsh)
		}
	}
}

func slicesInsert(s []string, at int, v ...string) []string {
	out := append([]string{}, s[:at]...)
	out = append(out, v...)
	return append(out, s[at:]...)
}

func TestShellenvDetectsTheShell(t *testing.T) {
	e, _ := dispatchEnv(t)
	t.Setenv("PATH", "/usr/bin")
	t.Setenv("SHELL", "/bin/zsh")
	sys := fakeSystem{parent: "fish"}
	e.sys = sys
	if got, _ := runCmd(t, e, "shellenv"); !strings.HasPrefix(got, "set --global --export HOMEBREW_PREFIX") {
		t.Errorf("parent fish: %q", got)
	}
	if got, _ := runCmd(t, e, "shellenv", "bash"); !strings.HasPrefix(got, "export HOMEBREW_PREFIX") {
		t.Errorf("an argument beats the parent: %q", got)
	}
	e.sys = fakeSystem{}
	if got, _ := runCmd(t, e, "shellenv"); !strings.Contains(got, "fpath[1,0]=") {
		t.Errorf("$SHELL zsh when the parent is unknown: %q", got)
	}
}

func TestShellenvPrintsNothingWhenThePathIsAlreadySet(t *testing.T) {
	e, prefix := dispatchEnv(t)
	t.Setenv("PATH", prefix+"/bin:"+prefix+"/sbin:/usr/bin")
	if got, err := runCmd(t, e, "shellenv", "zsh"); err != nil || got != "" {
		t.Errorf("shellenv = %q, %v, want no output", got, err)
	}
	t.Setenv("PATH", prefix+"/sbin:"+prefix+"/bin:/usr/bin")
	if got, _ := runCmd(t, e, "shellenv", "zsh"); got == "" {
		t.Error("shellenv printed nothing when sbin comes before bin")
	}
	t.Setenv("PATH", prefix+"/bin:"+prefix+"/sbin")
	if got, _ := runCmd(t, e, "shellenv", "zsh"); got != "" {
		t.Errorf("shellenv with exactly the two directories = %q", got)
	}
}

func TestShellenvHonoursHomebrewPrefix(t *testing.T) {
	e, _ := dispatchEnv(t)
	t.Setenv("PATH", "/usr/bin")
	other := t.TempDir()
	t.Setenv("HOMEBREW_PREFIX", other)
	if got, _ := runCmd(t, e, "shellenv", "bash"); !strings.HasPrefix(got, `export HOMEBREW_PREFIX="`+other+`";`) {
		t.Errorf("shellenv = %q", got)
	}
}

// clearConfigEnv makes the variables config reads unset, so the host's shell cannot change a result.
func clearConfigEnv(t *testing.T) {
	t.Helper()
	for _, v := range envVars {
		t.Setenv(v.name, "")
	}
	t.Setenv("HOMEBREW_DEV_CMD_RUN", "")
	t.Setenv("HOMEBREW_DEVELOPER", "")
	t.Setenv("HOMEBREW_AUTO_UPDATE_TAP", "")
}

func mustMkdir(t *testing.T, dirs ...string) {
	t.Helper()
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

func configFixture(t *testing.T) (e *env, prefix string, outputs map[string]string) {
	t.Helper()
	e, prefix = dispatchEnv(t)
	clearConfigEnv(t)
	clt := t.TempDir()
	mustMkdir(t, filepath.Join(prefix, ".git"))
	brewedGit := filepath.Join(prefix, "opt", "git", "bin", "git")
	outputs = map[string]string{
		"git -C " + prefix + " show -s --format=%H%n%cr%n%D HEAD": "f0d978b35cf8803c7f3ac877e051949767470cd1\n2 hours ago\nHEAD -> main, origin/main",
		"git -C " + prefix + " config --get remote.origin.url":    "https://github.com/Homebrew/brew",
		"/usr/bin/xcode-select -p":                                clt,
		brewedGit + " --version":                                  "git version 2.56.1",
		"/usr/bin/clang --version":                                "Apple clang version 21.0.0 (clang-2100.0.123.102)\nTarget: arm64-apple-darwin27.2.1",
		"/usr/bin/curl --version":                                 "curl 8.7.1 (x86_64-apple-darwin23.0) libcurl/8.7.1 (SecureTransport)",
		"uname -m":                                                "arm64",
		"/usr/sbin/sysctl -n hw.optional.arm64":                   "1",
		"/usr/sbin/sysctl -n sysctl.proc_translated":              "0",
	}
	e.sys = fakeSystem{outputs: outputs, cpus: 10, exe: "/usr/local/bin/brw", built: cellar.BuiltOn{CPUFamily: "arm_firestorm_icestorm", CLT: "27.2.0.0.1"}}
	return e, prefix, outputs
}

func TestConfigListsEverySectionBrwCanReport(t *testing.T) {
	e, prefix, _ := configFixture(t)
	repoDefault := e.defaultRepository()
	got, err := runCmd(t, e, "config")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(got, "\n"), "\n")
	want := []string{
		"HOMEBREW_VERSION: >=4.3.0 (shallow or no git repository)",
		"ORIGIN: https://github.com/Homebrew/brew",
		"HEAD: f0d978b35cf8803c7f3ac877e051949767470cd1",
		"Last commit: 2 hours ago",
		"Branch: main",
		"Core tap: N/A",
		"Core cask tap: N/A",
		"HOMEBREW_PREFIX: " + prefix,
	}
	if prefix != repoDefault {
		want = append(want, "HOMEBREW_REPOSITORY: "+prefix)
	}
	for i, w := range want {
		if i >= len(lines) || lines[i] != w {
			t.Fatalf("line %d = %q, want %q\nfull output:\n%s", i, lines[min(i, len(lines)-1)], w, got)
		}
	}
	rest := lines[len(want):]
	tail := []string{
		"brw: ", "CPU: deca-core 64-bit arm_firestorm_icestorm", "Clang: 21.0.0 build 2100",
		"Git: 2.56.1 => " + prefix + "/opt/git/bin/git", "Curl: 8.7.1 => /usr/bin/curl",
		"macOS: 26.0-arm64", "CLT: 27.2.0.0.1", "Xcode: N/A", "Rosetta 2: false",
	}
	if len(rest) != len(tail) {
		t.Fatalf("tail = %q, want %d lines", rest, len(tail))
	}
	for i, w := range tail {
		if !strings.HasPrefix(rest[i], w) {
			t.Errorf("tail line %d = %q, want prefix %q", i, rest[i], w)
		}
	}
	if !strings.HasSuffix(rest[0], " => /usr/local/bin/brw") {
		t.Errorf("brw line = %q", rest[0])
	}
}

func TestConfigShowsNonDefaultVariables(t *testing.T) {
	e, _, _ := configFixture(t)
	for k, v := range map[string]string{
		"HOMEBREW_CASK_OPTS":            `--no-quarantine --appdir='/Applications/x y' "q"`,
		"HOMEBREW_MAKE_JOBS":            "4",
		"HOMEBREW_NO_EMOJI":             "1",
		"HOMEBREW_ASK":                  "0",
		"HOMEBREW_GITHUB_API_TOKEN":     "secret",
		"HOMEBREW_CURL_RETRIES":         "3",
		"HOMEBREW_DOWNLOAD_CONCURRENCY": "auto",
		"HOMEBREW_FAIL_LOG_LINES":       "20",
		"HOMEBREW_UPGRADE_GREEDY":       "false",
		"HOMEBREW_NO_AUTOREMOVE":        "yes",
		"HOMEBREW_AUTO_UPDATE_SECS":     "86400",
		"HOMEBREW_BOTTLE_DOMAIN":        "https://ghcr.io/v2/homebrew/core",
		"HOMEBREW_DISPLAY":              ":0",
		"http_proxy":                    "http://p:1",
		"HOMEBREW_BUNDLE_DESCRIBE":      "off",
		"HOMEBREW_NOT_A_BREW_VARIABLE":  "1",
	} {
		t.Setenv(k, v)
	}
	got, err := runCmd(t, e, "config")
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Join([]string{
		"HOMEBREW_BUNDLE_DESCRIBE: false",
		`HOMEBREW_CASK_OPTS: ["--no-quarantine", "--appdir=/Applications/x y", "q"]`,
		"HOMEBREW_DISPLAY: :0",
		"HOMEBREW_FAIL_LOG_LINES: 20",
		"HOMEBREW_GITHUB_API_TOKEN: set",
		"HOMEBREW_MAKE_JOBS: 4",
		"HOMEBREW_NO_AUTOREMOVE: set",
		"HOMEBREW_NO_EMOJI: set",
		"http_proxy: http://p:1",
	}, "\n") + "\n"
	if !strings.Contains(got, want) {
		t.Errorf("config does not contain the sorted non-default variables:\n%s\nwant\n%s", got, want)
	}
}

func TestConfigDefaultsDependOnTheEnvironment(t *testing.T) {
	e, prefix, outputs := configFixture(t)
	t.Setenv("HOMEBREW_AUTO_UPDATE_SECS", "86400")
	if got, _ := runCmd(t, e, "config"); strings.Contains(got, "HOMEBREW_AUTO_UPDATE_SECS") {
		t.Errorf("86400 is the default:\n%s", got)
	}
	outputs["git -C "+prefix+" config --get homebrew.devcmdrun"] = "true"
	if got, _ := runCmd(t, e, "config"); !strings.Contains(got, "HOMEBREW_AUTO_UPDATE_SECS: 86400\n") {
		t.Errorf("86400 differs from the developer default:\n%s", got)
	}
	t.Setenv("HOMEBREW_AUTO_UPDATE_SECS", "3600")
	if got, _ := runCmd(t, e, "config"); strings.Contains(got, "HOMEBREW_AUTO_UPDATE_SECS") {
		t.Errorf("3600 is the developer default:\n%s", got)
	}
	t.Setenv("HOMEBREW_AUTO_UPDATE_SECS", "300")
	t.Setenv("HOMEBREW_NO_INSTALL_FROM_API", "1")
	if got, _ := runCmd(t, e, "config"); strings.Contains(got, "HOMEBREW_AUTO_UPDATE_SECS") {
		t.Errorf("300 is the default without the API:\n%s", got)
	}
}

func TestConfigRejectsBadCaskOpts(t *testing.T) {
	e, _, _ := configFixture(t)
	t.Setenv("HOMEBREW_CASK_OPTS", `--appdir="x`)
	_, err := runCmd(t, e, "config")
	if got := reportOf(t, err); !strings.HasPrefix(got, "Error: HOMEBREW_CASK_OPTS is not valid shell syntax: Unmatched quote") {
		t.Errorf("report = %q", got)
	}
}

func TestConfigReportsTheTaps(t *testing.T) {
	e, prefix, outputs := configFixture(t)
	core := filepath.Join(prefix, "Library", "Taps", "homebrew", "homebrew-core")
	mustMkdir(t, filepath.Join(core, ".git"))
	outputs["git -C "+core+" show -s --format=%H%n%cr%n%D HEAD"] = "e84f4bee97ca\n33 hours ago\nHEAD -> develop"
	outputs["git -C "+core+" config --get remote.origin.url"] = "https://example.com/core"
	e.client.CacheDir = t.TempDir()
	modified := time.Date(2026, 11, 27, 13, 41, 0, 0, time.UTC)
	for _, f := range []string{"formula.json", "cask.json"} {
		path := filepath.Join(e.client.CacheDir, f)
		if err := os.WriteFile(path, []byte("[]"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, modified, modified); err != nil {
			t.Fatal(err)
		}
	}
	got, err := runCmd(t, e, "config")
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Join([]string{
		"Core tap origin: https://example.com/core",
		"Core tap HEAD: e84f4bee97ca",
		"Core tap last commit: 33 hours ago",
		"Core tap branch: develop",
		"Core tap JSON: 27 Nov 13:41 UTC",
		"Core cask tap JSON: 27 Nov 13:41 UTC",
	}, "\n") + "\n"
	if !strings.Contains(got, want) {
		t.Errorf("config taps =\n%s\nwant\n%s", got, want)
	}
}

func TestConfigMarksNonDefaultLocations(t *testing.T) {
	e, prefix, _ := configFixture(t)
	mustMkdir(t, filepath.Join(prefix, "Homebrew", "Library"), filepath.Join(prefix, "Homebrew", "Cellar"))
	got, err := runCmd(t, e, "config")
	if err != nil || !strings.Contains(got, "HOMEBREW_REPOSITORY: "+prefix+"/Homebrew\nHOMEBREW_CELLAR: "+prefix+"/Homebrew/Cellar\n") {
		t.Errorf("config = %q, %v", got, err)
	}
}

func TestConfigRefusesNamedArguments(t *testing.T) {
	e, _, _ := configFixture(t)
	_, err := runCmd(t, e, "config", "foo")
	if got := reportOf(t, err); !strings.HasSuffix(got, "Error: Invalid usage: This command does not take named arguments.") ||
		!strings.HasPrefix(got, "Usage: brw config, --config\n") {
		t.Errorf("report = %q", got)
	}
}

func TestConfigAcceptsTheAlias(t *testing.T) {
	e, _, _ := configFixture(t)
	a, errA := runCmd(t, e, "--config")
	b, errB := runCmd(t, e, "config")
	if errA != nil || errB != nil || a != b {
		t.Errorf("--config differs from config: %v %v", errA, errB)
	}
}

func TestDescribeClangWithoutDeveloperTools(t *testing.T) {
	e, _, outputs := configFixture(t)
	delete(outputs, "/usr/bin/xcode-select -p")
	if got := e.describeClang(); got != "N/A" {
		t.Errorf("describeClang = %q, want N/A", got)
	}
}

func TestMetalToolchainAndXcode(t *testing.T) {
	e, _, outputs := configFixture(t)
	outputs["xcrun --find metal"] = "/Users/x/Library/Developer/Toolchains/MetalToolchain-v17.1.234.0/Metal.xctoolchain/usr/bin/metal"
	sys := e.sys.(fakeSystem)
	sys.built.Xcode = "26.0"
	e.sys = sys
	if got, _ := runCmd(t, e, "config"); !strings.Contains(got, "Xcode: 26.0\nMetal Toolchain: 17.0 (17A234)\n") {
		t.Errorf("config = %q", got)
	}
}

func TestEnvVarsAreUnique(t *testing.T) {
	seen := map[string]bool{}
	for _, v := range envVars {
		if seen[v.name] {
			t.Errorf("%s is listed twice", v.name)
		}
		seen[v.name] = true
	}
}

func TestShellSplit(t *testing.T) {
	for in, want := range map[string]string{
		``:                             `[]`,
		`--a --b`:                      `["--a", "--b"]`,
		`--appdir='/Applications/x y'`: `["--appdir=/Applications/x y"]`,
		`"a \"b\" \$c \d"`:             `["a \"b\" $c \\d"]`,
		`a\ b`:                         `["a b"]`,
		`  spaced   out  `:             `["spaced", "out"]`,
		`''`:                           `[""]`,
	} {
		got, err := shellSplit(in)
		if err != nil || rubyInspectList(got) != want {
			t.Errorf("shellSplit(%q) = %s, %v, want %s", in, rubyInspectList(got), err, want)
		}
	}
	if _, err := shellSplit(`"open`); err == nil {
		t.Error("an unmatched quote was accepted")
	}
}

func TestRubyToInt(t *testing.T) {
	for in, want := range map[string]int{"4": 4, "4abc": 4, "abc": 0, "": 0, "-3": -3, " 7": 7, "auto": 0} {
		if got := rubyToInt(in); got != want {
			t.Errorf("rubyToInt(%q) = %d, want %d", in, got, want)
		}
	}
}
