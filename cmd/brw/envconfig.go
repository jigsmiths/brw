package main

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

type envKind int

const (
	envText    envKind = iota // any value; the default is a string
	envFlag                   // false, no, off, nil and 0 are off
	envFlagSet                // any non-empty value is on
)

// dynamicDefault is a default that depends on the machine or on other variables.
type dynamicDefault int

const (
	dynNone dynamicDefault = iota
	dynAutoUpdateSecs
	dynCores
	dynSSHConfig
	dynCache
	dynLogs
	dynTemp
	dynWatchlist
)

// envVar is an entry of Homebrew::EnvConfig::ENVS.
type envVar struct {
	name      string
	kind      envKind
	defaultOn bool           // for flags
	fallback  string         // for text
	dynamic   dynamicDefault // for text
}

// envVars lists the variables brew's config reports when set to a non-default value.
var envVars = []envVar{
	{name: "HOMEBREW_ALLOWED_TAPS"},
	{name: "HOMEBREW_API_AUTO_UPDATE_SECS", fallback: "450"},
	{name: "HOMEBREW_API_DOMAIN", fallback: "https://formulae.brew.sh/api"},
	{name: "HOMEBREW_ARCH", fallback: "native"},
	{name: "HOMEBREW_ARTIFACT_DOMAIN"},
	{name: "HOMEBREW_ARTIFACT_DOMAIN_NO_FALLBACK", kind: envFlagSet},
	{name: "HOMEBREW_ASK", kind: envFlagSet, defaultOn: true},
	{name: "HOMEBREW_AUTO_UPDATE_QUIET", kind: envFlag},
	{name: "HOMEBREW_AUTO_UPDATE_SECS", dynamic: dynAutoUpdateSecs},
	{name: "HOMEBREW_AVOID_NESTED_SANDBOXING", kind: envFlagSet},
	{name: "HOMEBREW_BAT", kind: envFlag},
	{name: "HOMEBREW_BAT_CONFIG_PATH"},
	{name: "HOMEBREW_BAT_THEME"},
	{name: "HOMEBREW_BOTTLE_DOMAIN", fallback: "https://ghcr.io/v2/homebrew/core"},
	{name: "HOMEBREW_BREW_GIT_REMOTE", fallback: "https://github.com/Homebrew/brew"},
	{name: "HOMEBREW_BROWSER"},
	{name: "HOMEBREW_BUNDLE_DESCRIBE", kind: envFlag, defaultOn: true},
	{name: "HOMEBREW_BUNDLE_DUMP_DESCRIBE", kind: envFlag},
	{name: "HOMEBREW_BUNDLE_FORCE_INSTALL_CLEANUP", kind: envFlag},
	{name: "HOMEBREW_BUNDLE_INSTALL_CLEANUP", kind: envFlag},
	{name: "HOMEBREW_BUNDLE_JOBS", fallback: "auto"},
	{name: "HOMEBREW_BUNDLE_NO_DESCRIBE", kind: envFlag},
	{name: "HOMEBREW_BUNDLE_NO_JOBS", kind: envFlag},
	{name: "HOMEBREW_BUNDLE_NO_SECRETS", kind: envFlag, defaultOn: true},
	{name: "HOMEBREW_BUNDLE_SECRETS", kind: envFlag},
	{name: "HOMEBREW_BUNDLE_USER_CACHE"},
	{name: "HOMEBREW_CACHE", dynamic: dynCache},
	{name: "HOMEBREW_CASK_OPTS"},
	{name: "HOMEBREW_CASK_OPTS_BINARIES"},
	{name: "HOMEBREW_CASK_OPTS_REQUIRE_SHA"},
	{name: "HOMEBREW_CLEANUP_MAX_AGE_DAYS", fallback: "120"},
	{name: "HOMEBREW_CLEANUP_PERIODIC_FULL_DAYS", fallback: "30"},
	{name: "HOMEBREW_COLOR", kind: envFlagSet},
	{name: "HOMEBREW_CORE_GIT_REMOTE", fallback: "https://github.com/Homebrew/homebrew-core"},
	{name: "HOMEBREW_CURLRC"},
	{name: "HOMEBREW_CURL_PATH"},
	{name: "HOMEBREW_CURL_RETRIES", fallback: "3"},
	{name: "HOMEBREW_CURL_VERBOSE", kind: envFlag},
	{name: "HOMEBREW_DEBUG", kind: envFlagSet},
	{name: "HOMEBREW_DEVELOPER", kind: envFlagSet},
	{name: "HOMEBREW_DISABLE_DEBREW", kind: envFlag},
	{name: "HOMEBREW_DISABLE_LOAD_FORMULA", kind: envFlag},
	{name: "HOMEBREW_DISPLAY"},
	{name: "HOMEBREW_DISPLAY_INSTALL_TIMES", kind: envFlag},
	{name: "HOMEBREW_DOCKER_REGISTRY_BASIC_AUTH_TOKEN"},
	{name: "HOMEBREW_DOCKER_REGISTRY_TOKEN"},
	{name: "HOMEBREW_DOWNLOAD_CONCURRENCY", fallback: "auto"},
	{name: "HOMEBREW_EDITOR"},
	{name: "HOMEBREW_ENV_SYNC_STRICT", kind: envFlag},
	{name: "HOMEBREW_EVAL_ALL", kind: envFlag},
	{name: "HOMEBREW_FAIL_LOG_LINES", fallback: "15"},
	{name: "HOMEBREW_FORBIDDEN_CASKS"},
	{name: "HOMEBREW_FORBIDDEN_CASK_ARTIFACTS"},
	{name: "HOMEBREW_FORBIDDEN_FORMULAE"},
	{name: "HOMEBREW_FORBIDDEN_LICENSES"},
	{name: "HOMEBREW_FORBIDDEN_OWNER", fallback: "you"},
	{name: "HOMEBREW_FORBIDDEN_OWNER_CONTACT"},
	{name: "HOMEBREW_FORBIDDEN_TAPS"},
	{name: "HOMEBREW_FORBID_CASKS", kind: envFlag},
	{name: "HOMEBREW_FORBID_PACKAGES_FROM_PATHS", kind: envFlagSet, defaultOn: true},
	{name: "HOMEBREW_FORCE_API_AUTO_UPDATE", kind: envFlag},
	{name: "HOMEBREW_FORCE_BREWED_CA_CERTIFICATES", kind: envFlagSet},
	{name: "HOMEBREW_FORCE_BREWED_CURL", kind: envFlagSet},
	{name: "HOMEBREW_FORCE_BREWED_GIT", kind: envFlagSet},
	{name: "HOMEBREW_FORCE_BREW_WRAPPER"},
	{name: "HOMEBREW_FORCE_BREW_WRAPPER_HELP_MESSAGE"},
	{name: "HOMEBREW_FORCE_VENDOR_RUBY", kind: envFlagSet},
	{name: "HOMEBREW_FORMULA_BUILD_NETWORK"},
	{name: "HOMEBREW_FORMULA_POSTINSTALL_NETWORK"},
	{name: "HOMEBREW_FORMULA_TEST_NETWORK"},
	{name: "HOMEBREW_GITHUB_API_TOKEN"},
	{name: "HOMEBREW_GITHUB_PACKAGES_TOKEN"},
	{name: "HOMEBREW_GITHUB_PACKAGES_USER"},
	{name: "HOMEBREW_GIT_COMMITTER_EMAIL"},
	{name: "HOMEBREW_GIT_COMMITTER_NAME"},
	{name: "HOMEBREW_GIT_EMAIL"},
	{name: "HOMEBREW_GIT_NAME"},
	{name: "HOMEBREW_GIT_PATH"},
	{name: "HOMEBREW_INSTALL_BADGE", fallback: "🍺"},
	{name: "HOMEBREW_LIVECHECK_AUTOBUMP", kind: envFlag},
	{name: "HOMEBREW_LIVECHECK_WATCHLIST", dynamic: dynWatchlist},
	{name: "HOMEBREW_LOCK_CONTEXT"},
	{name: "HOMEBREW_LOGS", dynamic: dynLogs},
	{name: "HOMEBREW_MAKE_JOBS", dynamic: dynCores},
	{name: "HOMEBREW_NO_ANALYTICS", kind: envFlagSet},
	{name: "HOMEBREW_NO_ASK", kind: envFlagSet},
	{name: "HOMEBREW_NO_AUTOREMOVE", kind: envFlag},
	{name: "HOMEBREW_NO_AUTO_UPDATE", kind: envFlagSet},
	{name: "HOMEBREW_NO_BOOTSNAP", kind: envFlagSet},
	{name: "HOMEBREW_NO_CLEANUP_FORMULAE"},
	{name: "HOMEBREW_NO_COLOR", kind: envFlagSet},
	{name: "HOMEBREW_NO_EMOJI", kind: envFlagSet},
	{name: "HOMEBREW_NO_ENV_HINTS", kind: envFlagSet},
	{name: "HOMEBREW_NO_EVAL_ENV_SCRUBBING", kind: envFlag},
	{name: "HOMEBREW_NO_FORCE_BREW_WRAPPER", kind: envFlagSet},
	{name: "HOMEBREW_NO_GITHUB_API", kind: envFlag},
	{name: "HOMEBREW_NO_INSECURE_REDIRECT", kind: envFlag},
	{name: "HOMEBREW_NO_INSTALLED_DEPENDENTS_CHECK", kind: envFlag},
	{name: "HOMEBREW_NO_INSTALL_CLEANUP", kind: envFlagSet},
	{name: "HOMEBREW_NO_INSTALL_FROM_API", kind: envFlagSet},
	{name: "HOMEBREW_NO_INSTALL_UPGRADE", kind: envFlag},
	{name: "HOMEBREW_NO_PATH_SHADOW_CHECK", kind: envFlag},
	{name: "HOMEBREW_NO_RELOCATE_BUILD_PREFIX", kind: envFlag},
	{name: "HOMEBREW_NO_REQUIRE_TAP_TRUST", kind: envFlagSet},
	{name: "HOMEBREW_NO_SANDBOX_CASK", kind: envFlag},
	{name: "HOMEBREW_NO_SANDBOX_LINUX", kind: envFlagSet},
	{name: "HOMEBREW_NO_SUDO", kind: envFlagSet},
	{name: "HOMEBREW_NO_UPDATE_REPORT_NEW", kind: envFlag},
	{name: "HOMEBREW_NO_UPGRADE_AUTO_UPDATES_CASKS", kind: envFlagSet},
	{name: "HOMEBREW_NO_UPGRADE_QUIT_CASKS", kind: envFlag},
	{name: "HOMEBREW_NO_VERIFY_ATTESTATIONS", kind: envFlagSet},
	{name: "HOMEBREW_PIP_INDEX_URL", fallback: "https://pypi.org/simple"},
	{name: "HOMEBREW_PRY", kind: envFlag},
	{name: "HOMEBREW_REQUIRE_TAP_TRUST", kind: envFlagSet, defaultOn: true},
	{name: "HOMEBREW_SANDBOX_LINUX", kind: envFlagSet, defaultOn: true},
	{name: "HOMEBREW_SBOM", kind: envFlagSet, defaultOn: true},
	{name: "HOMEBREW_SIMULATE_MACOS_ON_LINUX", kind: envFlag},
	{name: "HOMEBREW_SKIP_OR_LATER_BOTTLES", kind: envFlag},
	{name: "HOMEBREW_SORBET_RECURSIVE", kind: envFlag},
	{name: "HOMEBREW_SORBET_RUNTIME", kind: envFlagSet},
	{name: "HOMEBREW_SSH_CONFIG_PATH", dynamic: dynSSHConfig},
	{name: "HOMEBREW_SUDO_THROUGH_SUDO_USER", kind: envFlag},
	{name: "HOMEBREW_SVN"},
	{name: "HOMEBREW_SYSTEM_ENV_TAKES_PRIORITY", kind: envFlagSet},
	{name: "HOMEBREW_TEMP", dynamic: dynTemp},
	{name: "HOMEBREW_UPDATE_TO_TAG", kind: envFlagSet},
	{name: "HOMEBREW_UPGRADE_AUTO_UPDATES_CASKS", kind: envFlagSet, defaultOn: true},
	{name: "HOMEBREW_UPGRADE_GREEDY", kind: envFlag},
	{name: "HOMEBREW_UPGRADE_GREEDY_CASKS"},
	{name: "HOMEBREW_USE_INTERNAL_API", kind: envFlagSet},
	{name: "HOMEBREW_VERBOSE", kind: envFlagSet},
	{name: "HOMEBREW_VERBOSE_USING_DOTS", kind: envFlag},
	{name: "HOMEBREW_VERIFY_ATTESTATIONS", kind: envFlagSet},
	{name: "SUDO_ASKPASS"},
	{name: "all_proxy"},
	{name: "ftp_proxy"},
	{name: "http_proxy"},
	{name: "https_proxy"},
	{name: "no_proxy"},
}

var falsyValues = []string{"false", "no", "off", "nil", "0"}

var sensitiveName = regexp.MustCompile(`(?i)(cookie|key|token|password|passphrase|auth)`)

// flagEnabled is how a flag reads value, which is not empty.
func (v envVar) flagEnabled(value string) bool {
	return v.kind == envFlagSet || !slices.Contains(falsyValues, strings.ToLower(value))
}

func (e *env) defaultText(v envVar) string {
	switch v.dynamic {
	case dynAutoUpdateSecs:
		switch {
		case os.Getenv("HOMEBREW_NO_INSTALL_FROM_API") != "" || os.Getenv("HOMEBREW_AUTO_UPDATE_TAP") != "":
			return "300"
		case e.devCommandRun():
			return "3600"
		}
		return "86400"
	case dynCores:
		return strconv.Itoa(e.sys.cpuCount())
	case dynSSHConfig:
		home, _ := os.UserHomeDir()
		return filepath.Join(home, ".ssh", "config")
	case dynCache:
		return brewDefaultCache(e.host.OS)
	case dynLogs:
		return e.defaultLogs()
	case dynTemp:
		return defaultTemp(e.host.OS)
	case dynWatchlist:
		return filepath.Join(e.configHome, "livecheck_watchlist.txt")
	}
	return v.fallback
}

// devCommandRun is brew.sh's HOMEBREW_DEV_CMD_RUN: set, or recorded in the repository's git config.
func (e *env) devCommandRun() bool {
	if os.Getenv("HOMEBREW_DEV_CMD_RUN") != "" {
		return true
	}
	if os.Getenv("HOMEBREW_DEVELOPER") != "" {
		return false
	}
	out, err := e.sys.output("git", "-C", e.locations().repository, "config", "--get", "homebrew.devcmdrun")
	return err == nil && out == "true"
}

func brewDefaultCache(goos string) string {
	home, _ := os.UserHomeDir()
	if goos == "darwin" {
		return filepath.Join(home, "Library", "Caches", "Homebrew")
	}
	cacheHome := os.Getenv("HOMEBREW_XDG_CACHE_HOME")
	if cacheHome == "" {
		cacheHome = filepath.Join(home, ".cache")
	}
	return filepath.Join(cacheHome, "Homebrew")
}

func (e *env) defaultLogs() string {
	home, _ := os.UserHomeDir()
	if e.host.OS == "darwin" {
		return filepath.Join(home, "Library", "Logs", "Homebrew")
	}
	return filepath.Join(brewDefaultCache(e.host.OS), "Logs")
}

func defaultTemp(goos string) string {
	if goos == "darwin" {
		return "/private/tmp"
	}
	if isDir("/var/tmp") {
		return "/var/tmp"
	}
	return "/tmp"
}

// nonDefaultVariables is Homebrew::EnvConfig.non_default_variables, sorted by name.
func (e *env) nonDefaultVariables() []envVar {
	var out []envVar
	for _, v := range envVars {
		value := os.Getenv(v.name)
		if value == "" {
			continue
		}
		var differs bool
		if v.kind == envText {
			differs = value != e.defaultText(v)
		} else {
			differs = v.flagEnabled(value) != v.defaultOn
		}
		if differs {
			out = append(out, v)
		}
	}
	slices.SortFunc(out, func(a, b envVar) int { return strings.Compare(a.name, b.name) })
	return out
}

// configValue is how the config listing shows a variable.
func (e *env) configValue(v envVar) (string, error) {
	value := os.Getenv(v.name)
	switch {
	case v.kind != envText:
		if v.flagEnabled(value) {
			return "set", nil
		}
		return "false", nil
	case v.name == "HOMEBREW_CASK_OPTS":
		opts, err := shellSplit(value)
		if err != nil {
			return "", brewError("HOMEBREW_CASK_OPTS is not valid shell syntax: " + err.Error())
		}
		return rubyInspectList(opts), nil
	case sensitiveName.MatchString(v.name):
		return "set", nil
	case v.name == "HOMEBREW_DOWNLOAD_CONCURRENCY":
		n := rubyToInt(value)
		if value == "auto" {
			n = e.sys.cpuCount() * 2
		}
		return strconv.Itoa(max(n, 1)), nil
	case v.name == "HOMEBREW_MAKE_JOBS":
		if n := rubyToInt(value); n > 0 {
			return strconv.Itoa(n), nil
		}
		return strconv.Itoa(e.sys.cpuCount()), nil
	}
	return value, nil
}

// rubyToInt is String#to_i: the leading integer, else 0.
func rubyToInt(s string) int {
	s = strings.TrimSpace(s)
	end := 0
	for end < len(s) && (s[end] >= '0' && s[end] <= '9' || end == 0 && (s[end] == '-' || s[end] == '+')) {
		end++
	}
	n, _ := strconv.Atoi(s[:end])
	return n
}
