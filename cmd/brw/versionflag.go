package main

import (
	"os"
	"path/filepath"
	"strings"
)

const (
	noGitRepository = "(no Git repository)"
	missingRepo     = "N/A"
)

// versionFlagCommand is brew's --version: the tool's own line, then the core and cask taps' revisions.
func versionFlagCommand(e *env, _ []string) error {
	loc := e.locations()
	lines := []string{strings.TrimSuffix(versionLine(buildInfo()), "\n")}
	core := filepath.Join(loc.library, "Taps", "homebrew", "homebrew-core")
	if os.Getenv("HOMEBREW_NO_INSTALL_FROM_API") != "" || isDir(core) {
		lines = append(lines, "Homebrew/homebrew-core "+e.tapVersionString(core))
	}
	if cask := filepath.Join(loc.library, "Taps", "homebrew", "homebrew-cask"); isDir(cask) {
		lines = append(lines, "Homebrew/homebrew-cask "+e.tapVersionString(cask))
	}
	return e.println(lines...)
}

func (e *env) tapVersionString(repo string) string {
	if !isDir(repo) {
		return missingRepo
	}
	out, _ := e.sys.output("git", "-C", repo, "log", "-1", "--format=%h %cd", "--date=short", "HEAD")
	if out == "" {
		return noGitRepository
	}
	revision, date, _ := strings.Cut(out, " ")
	return "(git revision " + revision + "; last commit " + date + ")"
}
