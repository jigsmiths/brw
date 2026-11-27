package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/jigsmiths/brw/internal/platform"
)

// cltPath is where the Command Line Tools install; a variable so tests can point it elsewhere.
var cltPath = "/Library/Developer/CommandLineTools"

const (
	superenvShims    = "Homebrew/shims/mac/super"
	openGLFrameworks = "System/Library/Frameworks/OpenGL.framework/Versions/Current"
)

type shellKind string

const (
	shellNone shellKind = ""
	shellBash shellKind = "bash"
	shellCsh  shellKind = "csh"
	shellFish shellKind = "fish"
	shellKsh  shellKind = "ksh"
	shellMksh shellKind = "mksh"
	shellPwsh shellKind = "pwsh"
	shellRc   shellKind = "rc"
	shellSh   shellKind = "sh"
	shellTcsh shellKind = "tcsh"
	shellZsh  shellKind = "zsh"
)

var knownShells = []shellKind{shellBash, shellCsh, shellFish, shellKsh, shellMksh, shellPwsh, shellRc, shellSh, shellTcsh, shellZsh}

// shellFromPath is Utils::Shell.from_path.
func shellFromPath(p string) shellKind {
	name := filepath.Base(p)
	if i := strings.Index(name, "-"); i >= 0 {
		name = name[:i]
	}
	if k := shellKind(name); slices.Contains(knownShells, k) {
		return k
	}
	return shellNone
}

// buildEnvKeys is BuildEnvironment::KEYS, the order --env prints.
var buildEnvKeys = []string{
	"CC", "CXX", "LD", "OBJC", "OBJCXX",
	"HOMEBREW_CC",
	"CFLAGS", "CXXFLAGS", "CPPFLAGS", "LDFLAGS", "SDKROOT", "MAKEFLAGS",
	"CMAKE_PREFIX_PATH", "CMAKE_INCLUDE_PATH", "CMAKE_LIBRARY_PATH", "CMAKE_FRAMEWORK_PATH",
	"MACOSX_DEPLOYMENT_TARGET", "PKG_CONFIG_PATH", "PKG_CONFIG_LIBDIR",
	"HOMEBREW_DEBUG", "HOMEBREW_MAKE_JOBS", "HOMEBREW_VERBOSE",
	"all_proxy", "ftp_proxy", "http_proxy", "https_proxy", "no_proxy",
	"HOMEBREW_SVN", "HOMEBREW_GIT",
	"HOMEBREW_SDKROOT",
	"MAKE", "GIT", "CPP",
	"ACLOCAL_PATH", "PATH", "CPATH",
	"LD_LIBRARY_PATH", "LD_RUN_PATH", "LD_PRELOAD", "LIBRARY_PATH",
}

var passThroughEnv = []string{"HOMEBREW_DEBUG", "HOMEBREW_VERBOSE", "all_proxy", "ftp_proxy", "http_proxy", "https_proxy", "no_proxy"}

var envSpec = commandSpec{
	usage: "brw --env, environment [--shell=] [--plain] [formula ...]",
	desc: `Summarise brw's build environment as a plain list.

If the command's output is sent through a pipe and no shell is specified, the
list is formatted for export to bash(1) unless --plain is passed.`,
	options: []optionSpec{
		{names: []string{"--shell"}, value: true, desc: "Generate a list of environment variables for the specified shell, or `--shell=auto` to detect the current shell."},
		{names: []string{"--plain"}, desc: "Generate plain output even when piped."},
	},
}

func envCommand(e *env, args []string) error {
	p, done, err := envSpec.start(e, args)
	if done || err != nil {
		return err
	}
	loc := e.locations()
	if len(p.named) > 0 {
		if _, err := e.resolveFormulae(context.Background(), loc, p.named, formulaOnlyMessage, true); err != nil {
			return err
		}
		return brewError("brw --env does not support formula arguments")
	}
	if e.host.OS != "darwin" {
		return brewError("brw --env only supports macOS")
	}
	env, err := e.superenv(loc, p.universal.Debug, p.universal.Verbose)
	if err != nil {
		return err
	}
	shell := e.envShell(p)
	for _, key := range buildEnvKeys {
		value, ok := env[key]
		if !ok {
			continue
		}
		if shell == shellNone {
			if env["CC"] == env["HOMEBREW_CC"] && slices.Contains([]string{"CC", "CXX", "OBJC", "OBJCXX"}, key) {
				continue
			}
			if err := e.println(key + ": " + value); err != nil {
				return err
			}
			continue
		}
		if err := e.println(exportValue(key, value, shell)); err != nil {
			return err
		}
	}
	return nil
}

func (e *env) envShell(p parsedArgs) shellKind {
	switch {
	case p.set["--plain"]:
		return shellNone
	case !p.set["--shell"]:
		if e.tty {
			return shellNone
		}
		return shellBash
	case p.value["--shell"] == "auto":
		if s := shellFromPath(e.sys.parentProcessName()); s != shellNone {
			return s
		}
		return shellFromPath(os.Getenv("SHELL"))
	}
	return shellFromPath(p.value["--shell"])
}

// exportValue is Utils::Shell.export_value.
func exportValue(key, value string, shell shellKind) string {
	switch shell {
	case shellFish:
		return "set -gx " + key + " " + shQuote(value)
	case shellPwsh:
		return "$env:" + key + " = " + pwshQuote(value)
	case shellRc:
		return key + "=(" + pwshQuote(value) + ")"
	case shellCsh, shellTcsh:
		return "setenv " + key + " " + strings.ReplaceAll(shQuote(value), "'\n'", "'\\\n'") + ";"
	}
	return "export " + key + "=" + shQuote(value)
}

func pwshQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// superenv is the environment brew builds with when no formula is named, as Superenv sets it up on macOS.
func (e *env) superenv(loc locations, debug, verbose bool) (map[string]string, error) {
	if cc := os.Getenv("HOMEBREW_CC"); cc != "" && cc != "clang" {
		return nil, brewError("brw --env only supports the clang compiler")
	}
	sdk, withoutCLT, err := e.macSDK()
	if err != nil {
		return nil, err
	}
	shims, err := filepath.EvalSymlinks(filepath.Join(loc.library, superenvShims, "bin"))
	if err != nil {
		return nil, brewError("the compiler shims are missing: " + err.Error())
	}
	jobs := e.makeJobs()
	major, err := platform.MacMajor(e.host.MacVersion)
	if err != nil {
		return nil, err
	}
	env := map[string]string{
		"CC": "clang", "CXX": "clang++", "OBJC": "clang", "OBJCXX": "clang++", "HOMEBREW_CC": "clang",
		"MAKEFLAGS":          "-j" + strconv.Itoa(jobs),
		"HOMEBREW_MAKE_JOBS": strconv.Itoa(jobs),
		"HOMEBREW_GIT":       e.selectGit(loc),
	}
	if v := os.Getenv("MAKEFLAGS"); v != "" {
		env["MAKEFLAGS"] = v
	}
	set := func(key string, dirs ...string) {
		if v := existingPaths(dirs...); v != "" {
			env[key] = v
		}
	}
	openGL := filepath.Join(sdk, openGLFrameworks)
	includes := []string{openGL + "/Headers"}
	frameworks := []string{}
	if withoutCLT {
		includes = slices.Insert(includes, 0, sdk+"/usr/include/apache2")
		frameworks = append(frameworks, sdk+"/System/Library/Frameworks")
	}
	set("CMAKE_PREFIX_PATH", filepath.Dir(shims), loc.prefix)
	set("CMAKE_FRAMEWORK_PATH", frameworks...)
	set("CMAKE_INCLUDE_PATH", includes...)
	set("CMAKE_LIBRARY_PATH", openGL+"/Libraries")
	env["PKG_CONFIG_LIBDIR"] = existingPaths("/usr/lib/pkgconfig", filepath.Join(loc.library, "Homebrew/os/mac/pkgconfig", strconv.Itoa(major)))
	env["HOMEBREW_SDKROOT"] = sdk
	set("ACLOCAL_PATH", filepath.Join(loc.prefix, "share/aclocal"))
	set("PATH", shims, "/usr/bin", "/bin", "/usr/sbin", "/sbin")
	for _, k := range passThroughEnv {
		if v := os.Getenv(k); v != "" {
			env[k] = v
		}
	}
	if debug {
		env["HOMEBREW_DEBUG"] = "1"
	}
	if verbose {
		env["HOMEBREW_VERBOSE"] = "1"
	}
	return env, nil
}

func (e *env) makeJobs() int {
	if n, err := strconv.Atoi(os.Getenv("HOMEBREW_MAKE_JOBS")); err == nil && n > 0 {
		return n
	}
	return e.sys.cpuCount()
}

func existingPaths(dirs ...string) string {
	var out []string
	for _, d := range dirs {
		if _, err := os.Stat(d); err == nil {
			out = append(out, d)
		}
	}
	return strings.Join(out, ":")
}

// macSDK is MacOS.sdk: the SDK named for the macOS major version, from the CLT or else Xcode.
func (e *env) macSDK() (path string, withoutCLT bool, err error) {
	major, err := platform.MacMajor(e.host.MacVersion)
	if err != nil {
		return "", false, err
	}
	name := "MacOSX" + strconv.Itoa(major) + ".sdk"
	if isDir(filepath.Join(cltPath, "usr", "bin")) {
		return filepath.Join(cltPath, "SDKs", name), false, nil
	}
	dev, devErr := e.sys.output("/usr/bin/xcode-select", "-p")
	if devErr != nil || dev == "" {
		return "", false, brewError("Xcode or the Command Line Tools are required")
	}
	return filepath.Join(dev, "Platforms/MacOSX.platform/Developer/SDKs", name), true, nil
}

// selectGit picks the newest of the brewed and system git, the brewed one first on a tie, as select_tool does.
func (e *env) selectGit(loc locations) string {
	candidates := []string{filepath.Join(loc.prefix, "opt/git/bin/git")}
	if dev, err := e.sys.output("/usr/bin/xcode-select", "-p"); err == nil && dev != "" && dev != "/" {
		candidates = append(candidates, filepath.Join(dev, "usr/bin/git"))
	}
	best := ""
	bestVersion := minimumGit
	for _, c := range candidates {
		out, err := e.sys.output(c, "--version")
		if err != nil {
			continue
		}
		if v, ok := parseGitVersion(out); ok && (best == "" && !v.older(bestVersion) || v.newer(bestVersion)) {
			best, bestVersion = c, v
		}
	}
	if best == "" {
		return "/usr/bin/false"
	}
	return best
}

type gitVersion struct{ major, minor int }

var minimumGit = gitVersion{2, 30}

func (v gitVersion) older(o gitVersion) bool {
	return v.major < o.major || v.major == o.major && v.minor < o.minor
}

func (v gitVersion) newer(o gitVersion) bool { return o.older(v) }

// parseGitVersion reads "git version 2.56.1 (Apple Git-1)" as major.minor.
func parseGitVersion(out string) (gitVersion, bool) {
	fields := strings.Fields(out)
	if len(fields) < 3 {
		return gitVersion{}, false
	}
	major, rest, ok := strings.Cut(fields[2], ".")
	minor, _, _ := strings.Cut(rest, ".")
	maj, err1 := strconv.Atoi(major)
	mi, err2 := strconv.Atoi(minor)
	return gitVersion{maj, mi}, ok && err1 == nil && err2 == nil
}
