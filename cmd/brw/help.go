package main

import (
	"embed"
	"errors"
	"fmt"
	"slices"
)

//go:embed help/*.txt
var helpFiles embed.FS

var errHelpShown = errors.New("help shown")

func helpFor(cmd string) (string, bool) {
	if b, err := helpFiles.ReadFile("help/" + cmd + ".txt"); err == nil {
		return string(b), true
	}
	if spec, ok := commandSpecs[cmd]; ok {
		return spec.help() + "\n", true
	}
	return "", false
}

var commandSpecs = map[string]commandSpec{
	"--env":      envSpec,
	"config":     configSpec,
	"--prefix":   prefixSpec,
	"--cellar":   cellarSpec,
	"--caskroom": caskroomSpec,
	"--cache":    cacheSpec,
}

func helpCommand(e *env, args []string) error {
	if len(args) == 0 {
		_, err := fmt.Fprintln(e.out, usage)
		return err
	}
	cmd := resolveAlias(args[0])
	text, ok := helpFor(cmd)
	switch {
	case ok:
	case slices.Contains(brwCommands, cmd):
		text = usage + "\n"
	default:
		return unknownCommand{args[0]}
	}
	_, err := fmt.Fprint(e.out, text)
	return err
}
