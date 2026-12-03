package main

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/jigsmiths/brw/internal/opts"
	"github.com/jigsmiths/brw/internal/ui"
)

type flagSet struct {
	*opts.Set
	e    *env
	name string
}

func newFlagSet(e *env, name string) *flagSet {
	return &flagSet{Set: opts.New(), e: e, name: name}
}

func parse(fs *flagSet, args []string) ([]string, error) {
	pos, err := fs.Parse(args)
	if errors.Is(err, opts.ErrHelp) {
		text, _ := helpFor(fs.name)
		if _, werr := fmt.Fprint(fs.e.out, text); werr != nil {
			return nil, werr
		}
		return nil, errHelpShown
	}
	if err != nil {
		if name, ok := strings.CutPrefix(err.Error(), "invalid option: "); ok {
			return nil, helpInvalidOption{fs.name, name}
		}
		return nil, err
	}
	fs.e.quiet, fs.e.verbose, fs.e.debug = fs.Universal.Quiet, fs.Universal.Verbose, fs.Universal.Debug
	return pos, nil
}

type jsonVersion int

const (
	jsonOff jsonVersion = iota
	jsonV1
	jsonV2
)

type helpUsage struct{ cmd, msg string }

func (e helpUsage) Error() string { return "Invalid usage: " + e.msg }
func (e helpUsage) report(w io.Writer) {
	text, _ := helpFor(e.cmd)
	_, _ = io.WriteString(w, text+"\n")
	ui.Error(w, e)
}

// helpInvalidOption is brew's OptionParser failure: help, then the error with no blank line between.
type helpInvalidOption struct{ cmd, name string }

func (e helpInvalidOption) Error() string { return "invalid option: " + e.name }
func (e helpInvalidOption) report(w io.Writer) {
	text, _ := helpFor(e.cmd)
	_, _ = io.WriteString(w, text)
	ui.Error(w, e)
}

var requiredArgKind = map[string]string{
	"search":    "text or regex",
	"uses":      "formula",
	"pin":       installedKind,
	"unpin":     installedKind,
	"link":      installedKind,
	"unlink":    installedKind,
	"uninstall": installedKind,
	"reinstall": "formula or cask",
	"install":   "formula or cask",
	"untap":     "tap",
}

const installedKind = "installed formula or installed cask"

func requireArgs(fs *flagSet, args []string) error {
	if len(args) > 0 {
		return nil
	}
	return helpUsage{fs.name, "This command requires at least 1 " + requiredArgKind[fs.name] + " argument."}
}

func jsonFlag(fs *flagSet, bare string) func() (jsonVersion, error) {
	var value string
	fs.OptionalStringVar(&value, "json", bare, "print JSON")
	return func() (jsonVersion, error) {
		var passed bool
		fs.Visit(func(name string) { passed = passed || name == "json" })
		switch {
		case !passed:
			return jsonOff, nil
		case value == "v1":
			return jsonV1, nil
		case value == "v2":
			return jsonV2, nil
		}
		return jsonOff, helpUsage{fs.name, "invalid JSON version: " + value}
	}
}

func prefixFlag(e *env, fs *flagSet) *string {
	return fs.String("prefix", defaultPrefix(e.host), "brw prefix")
}

func changeFlags(e *env, fs *flagSet, dryRun *bool) (prefix, journal *string) {
	prefix = prefixFlag(e, fs)
	journal = fs.String("journal", "", "append changes to this file")
	if dryRun != nil {
		fs.BoolVar(dryRun, "dry-run", false, "show what would change")
		fs.BoolVar(dryRun, "n", false, "show what would change")
	}
	return prefix, journal
}
func kindFlags(fs *flagSet) func() (formulaOnly, caskOnly bool, err error) {

	var formula, cask bool
	for _, n := range []string{"formula", "formulae"} {
		fs.BoolVar(&formula, n, false, "only formulae")
	}
	for _, n := range []string{"cask", "casks"} {
		fs.BoolVar(&cask, n, false, "only casks")
	}
	return func() (bool, bool, error) {
		if formula && cask {
			return false, false, errors.New("--formula and --cask are mutually exclusive")
		}
		return formula, cask, nil
	}
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func lines(names []string) string {
	if len(names) == 0 {
		return ""
	}
	return strings.Join(names, "\n") + "\n"
}
