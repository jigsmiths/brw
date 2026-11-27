package main

import (
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/jigsmiths/brw/internal/ui"
)

var commandAliases = map[string]string{
	"ls":           "list",
	"homepage":     "home",
	"-S":           "search",
	"up":           "update",
	"ln":           "link",
	"instal":       "install",
	"uninstal":     "uninstall",
	"post_install": "postinstall",
	"rm":           "uninstall",
	"remove":       "uninstall",
	"abv":          "info",
	"dr":           "doctor",
	"--repo":       "--repository",
	"environment":  "--env",
	"--config":     "config",
	"-v":           "--version",
	"lc":           "livecheck",
	"tc":           "typecheck",
	"x":            "exec",
}

func resolveAlias(cmd string) string {
	if resolved, ok := commandAliases[cmd]; ok {
		return resolved
	}
	return cmd
}

// brwCommands are the commands run dispatches, without aliases.
var brwCommands = []string{
	"help", "list", "search", "deps", "uses", "outdated", "info", "install", "reinstall", "upgrade", "leaves",
	"uninstall", "autoremove", "link", "unlink", "cleanup", "pin", "unpin", "services", "version", "update",
	"trust", "untrust", "tap", "untap", "tag", "config", "shellenv",
	"--prefix", "--cellar", "--caskroom", "--cache", "--repository", "--taps", "--version", "--env",
}

// reportedError prints itself to stderr as brew prints the same failure.
type reportedError interface {
	error
	report(w io.Writer)
}

type brewError string

func (e brewError) Error() string      { return string(e) }
func (e brewError) report(w io.Writer) { ui.Error(w, e) }

// unknownCommand is brew's UsageError for a command it does not know.
type unknownCommand struct{ name string }

func (e unknownCommand) Error() string { return "Unknown command: brw " + e.name }

func (e unknownCommand) report(w io.Writer) {
	dictionary := slices.Concat(brwCommands, slices.Collect(maps.Keys(commandAliases)))
	slices.Sort(dictionary)
	msg := "Invalid usage: " + e.Error()
	if s := spellSuggestions(dictionary, e.name); len(s) > 0 {
		msg += "\nDid you mean " + orSentence(s) + "?"
	}
	_, _ = io.WriteString(w, usage+"\n\n")
	ui.Errorf(w, "%s", msg)
}

// validCommandName is brew's Commands.valid_cmd_name?.
func validCommandName(cmd string) bool {
	return !strings.Contains(cmd, "/") && cmd != "." && cmd != ".."
}
