package main

import (
	"errors"
	"fmt"
	"strings"

	"github.com/jigsmiths/brw/internal/opts"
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
		return nil, err
	}
	fs.e.quiet, fs.e.verbose, fs.e.debug = fs.Universal.Quiet, fs.Universal.Verbose, fs.Universal.Debug
	return pos, nil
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
