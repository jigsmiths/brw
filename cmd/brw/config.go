package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	noValue            = "(none)"
	neverCommitted     = "never"
	detachedHead       = "HEAD"
	jsonTimeLayout     = "02 Jan 15:04 UTC"
	coreTapRemote      = "https://github.com/Homebrew/homebrew-core"
	caskTapRemote      = "https://github.com/Homebrew/homebrew-cask"
	metalToolchainBase = 'A' - 1
	xcodeWithMetal     = 26
	intelRepository    = "/usr/local/Homebrew"
)

var (
	clangVersionPattern = regexp.MustCompile(`(?:clang|LLVM) version (\d+\.\d+(?:\.\d+)?)`)
	clangBuildPattern   = regexp.MustCompile(`clang-(\d{2,})`)
	gitVersionPattern   = regexp.MustCompile(`git version ([\d.]+)`)
	curlVersionPattern  = regexp.MustCompile(`(?m)^curl ([\d.]+)`)
	metalPattern        = regexp.MustCompile(`MetalToolchain-v(\d+)\.(\d+)\.(\d+)\.(\d+)`)
	headRefPattern      = regexp.MustCompile(`^HEAD -> ([^,\n]+)`)
)

var configSpec = commandSpec{
	usage: "brw config, --config",
	desc: `Show brw and system configuration info useful for debugging. If you file a
bug report, you will be required to provide this information.`,
	named: namedNone,
}

// configCommand is brew's config: SystemConfig.dump_verbose_config, with brw where brew reports Ruby.
func configCommand(e *env, args []string) error {
	_, done, err := configSpec.start(e, args)
	if done || err != nil {
		return err
	}
	loc := e.locations()
	var lines []string
	lines = append(lines, e.homebrewConfig(loc)...)
	lines = append(lines, e.coreTapConfig(loc)...)
	envLines, err := e.homebrewEnvConfig(loc)
	if err != nil {
		return err
	}
	lines = append(lines, envLines...)
	if e.host.OS == "darwin" {
		lines = append(lines, e.hardwareConfig()...)
	}
	lines = append(lines, e.hostSoftwareConfig(loc)...)
	if e.host.OS == "darwin" {
		lines = append(lines, e.macosConfig()...)
	}
	return e.println(lines...)
}

type headInfo struct{ head, lastCommit, branch string }

// headInfo is GitRepository#head_info; a missing repository gives brew's placeholders.
func (e *env) headInfo(repo string) headInfo {
	info := headInfo{head: noValue, lastCommit: neverCommitted, branch: noValue}
	if _, err := os.Stat(filepath.Join(repo, ".git")); err != nil {
		return info
	}
	out, err := e.sys.output("git", "-C", repo, "show", "-s", "--format=%H%n%cr%n%D", "HEAD")
	if err != nil {
		return info
	}
	lines := strings.Split(out, "\n")
	info.head, info.lastCommit, info.branch = lines[0], "", detachedHead
	if len(lines) > 1 {
		info.lastCommit = lines[1]
	}
	if len(lines) > 2 {
		if m := headRefPattern.FindStringSubmatch(lines[2]); m != nil {
			info.branch = m[1]
		}
	}
	return info
}

func (e *env) originURL(repo string) string {
	if _, err := os.Stat(filepath.Join(repo, ".git")); err != nil {
		return noValue
	}
	if out, err := e.sys.output("git", "-C", repo, "config", "--get", "remote.origin.url"); err == nil && out != "" {
		return out
	}
	return noValue
}

func (e *env) homebrewConfig(loc locations) []string {
	info := e.headInfo(loc.repository)
	return []string{
		"HOMEBREW_VERSION: " + homebrewVersion(loc.prefix),
		"ORIGIN: " + e.originURL(loc.repository),
		"HEAD: " + info.head,
		"Last commit: " + info.lastCommit,
		"Branch: " + info.branch,
	}
}

func (e *env) coreTapConfig(loc locations) []string {
	core := e.tapConfig("Core tap", filepath.Join(loc.library, "Taps", "homebrew", "homebrew-core"), coreTapRemote, "formula.json")
	cask := e.tapConfig("Core cask tap", filepath.Join(loc.library, "Taps", "homebrew", "homebrew-cask"), caskTapRemote, "cask.json")
	return append(core, cask...)
}

// tapConfig is SystemConfig.dump_tap_config. The JSON line reports the index file brw reads, not brew's own.
func (e *env) tapConfig(label, dir, defaultRemote, indexFile string) []string {
	var lines []string
	installed := isDir(dir)
	if installed {
		if remote := e.originURL(dir); remote != defaultRemote {
			lines = append(lines, label+" origin: "+remote)
		}
		info := e.headInfo(dir)
		lines = append(lines, label+" HEAD: "+info.head, label+" last commit: "+info.lastCommit)
		if info.branch != "main" && info.branch != "master" {
			lines = append(lines, label+" branch: "+info.branch)
		}
	}
	if modified, ok := e.indexModified(indexFile); ok {
		lines = append(lines, label+" JSON: "+modified.UTC().Format(jsonTimeLayout))
	} else if !installed {
		lines = append(lines, label+": N/A")
	}
	return lines
}

func (e *env) indexModified(file string) (time.Time, bool) {
	c, err := e.apiClient()
	if err != nil {
		return time.Time{}, false
	}
	fi, err := os.Stat(filepath.Join(c.CacheDir, file))
	if err != nil {
		return time.Time{}, false
	}
	return fi.ModTime(), true
}

func (e *env) defaultRepository() string {
	switch {
	case e.host.OS == "linux":
		return "/home/linuxbrew/.linuxbrew/Homebrew"
	case e.host.Arch == "arm64":
		return "/opt/homebrew"
	}
	return intelRepository
}

func (e *env) homebrewEnvConfig(loc locations) ([]string, error) {
	lines := []string{"HOMEBREW_PREFIX: " + loc.prefix}
	if loc.repository != e.defaultRepository() {
		lines = append(lines, "HOMEBREW_REPOSITORY: "+loc.repository)
	}
	if loc.cellar != filepath.Join(e.hostPrefix(), "Cellar") {
		lines = append(lines, "HOMEBREW_CELLAR: "+loc.cellar)
	}
	for _, v := range e.nonDefaultVariables() {
		value, err := e.configValue(v)
		if err != nil {
			return nil, err
		}
		lines = append(lines, v.name+": "+value)
	}
	version := strings.TrimPrefix(strings.TrimSpace(versionLine(buildInfo())), "brw ")
	return append(lines, "brw: "+version+" => "+e.sys.executablePath()), nil
}

var coreCountWords = map[int]string{1: "single", 2: "dual", 4: "quad", 6: "hexa", 8: "octa", 10: "deca", 12: "dodeca"}

const cpuBits = 64

func (e *env) hardwareConfig() []string {
	cores := e.sys.cpuCount()
	words, ok := coreCountWords[cores]
	if !ok {
		words = strconv.Itoa(cores)
	}
	return []string{"CPU: " + words + "-core " + strconv.Itoa(cpuBits) + "-bit " + e.sys.builtOn().CPUFamily}
}

func (e *env) hostSoftwareConfig(loc locations) []string {
	return []string{"Clang: " + e.describeClang(), "Git: " + e.describeGit(loc), "Curl: " + e.describeCurl()}
}

func (e *env) describeClang() string {
	if e.host.OS == "darwin" {
		if dev, err := e.sys.output("/usr/bin/xcode-select", "-p"); err != nil || dev == "" {
			return "N/A"
		}
	}
	out, err := e.sys.output("/usr/bin/clang", "--version")
	if err != nil {
		return "N/A"
	}
	m := clangVersionPattern.FindStringSubmatch(out)
	if m == nil {
		return "N/A"
	}
	build := "(parse error)"
	if b := clangBuildPattern.FindStringSubmatch(out); b != nil {
		build = b[1]
	}
	return m[1] + " build " + build
}

func (e *env) describeGit(loc locations) string {
	git := e.selectGit(loc)
	out, err := e.sys.output(git, "--version")
	if err != nil {
		return "N/A"
	}
	m := gitVersionPattern.FindStringSubmatch(out)
	if m == nil {
		return "N/A"
	}
	return m[1] + " => " + git
}

const curlExecutable = "/usr/bin/curl"

func (e *env) describeCurl() string {
	out, err := e.sys.output(curlExecutable, "--version")
	if err != nil {
		return "N/A"
	}
	m := curlVersionPattern.FindStringSubmatch(out)
	if m == nil {
		return "N/A"
	}
	return m[1] + " => " + curlExecutable
}

func (e *env) macosConfig() []string {
	built := e.sys.builtOn()
	kernel, _ := e.sys.output("uname", "-m")
	clt := built.CLT
	if clt == "" {
		clt = "N/A"
	}
	xcode := built.Xcode
	if xcode == "" {
		xcode = "N/A"
	}
	lines := []string{"macOS: " + e.host.MacVersion + "-" + kernel, "CLT: " + clt, "Xcode: " + xcode}
	arm := e.host.Arch == "arm64"
	if major, _, _ := strings.Cut(built.Xcode, "."); arm && built.Xcode != "" && rubyToInt(major) >= xcodeWithMetal {
		lines = append(lines, "Metal Toolchain: "+e.metalToolchain())
	}
	if out, err := e.sys.output("/usr/sbin/sysctl", "-n", "hw.optional.arm64"); err == nil && out == "1" {
		translated, _ := e.sys.output("/usr/sbin/sysctl", "-n", "sysctl.proc_translated")
		lines = append(lines, "Rosetta 2: "+strconv.FormatBool(translated == "1"))
	}
	return lines
}

func (e *env) metalToolchain() string {
	out, err := e.sys.output("xcrun", "--find", "metal")
	if err != nil {
		return "N/A"
	}
	m := metalPattern.FindStringSubmatch(out)
	if m == nil {
		return "N/A"
	}
	letter := rune(metalToolchainBase) + rune(rubyToInt(m[2]))
	return m[1] + "." + m[4] + " (" + m[1] + string(letter) + m[3] + ")"
}
