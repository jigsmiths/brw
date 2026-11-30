package main

import (
	"errors"
	"io"
	"strings"

	"github.com/jigsmiths/brw/internal/caskroom"
	"github.com/jigsmiths/brw/internal/cellar"
	"github.com/jigsmiths/brw/internal/ui"
)

func list(e *env, args []string) error {
	fs := newFlagSet(e, "list")
	prefix := prefixFlag(e, fs)
	versions := fs.Bool("versions", false, "show installed versions")
	pinned := fs.Bool("pinned", false, "list only pinned formulae")
	multiple := fs.Bool("multiple", false, "only formulae with several versions installed")
	fullName := fs.Bool("full-name", false, "print formulae with fully-qualified names")
	kinds := kindFlags(fs)
	rest, err := parse(fs, args)
	if err != nil {
		return err
	}
	formulaOnly, caskOnly, err := kinds()
	if err != nil {
		return err
	}
	if err := listConflicts(*multiple, *pinned, *fullName, *versions, caskOnly); err != nil {
		return err
	}
	l := lister{e: e, prefix: *prefix, formulaOnly: formulaOnly, caskOnly: caskOnly}
	switch {
	case *fullName:
		return l.fullNames(rest)
	case *pinned:
		return l.pinned(rest, *versions)
	case *multiple || *versions:
		if len(rest) > 0 {
			return l.versionsOf(rest, *multiple)
		}
	case len(rest) > 0:
		return l.files(rest)
	}

	// brew headings each kind on a terminal unless one kind was asked for.
	headings := e.tty && !formulaOnly && !caskOnly
	var out string
	if !caskOnly {
		s, err := e.listFormulae(*prefix, *versions || *multiple, *multiple, headings)
		if err != nil {
			return err
		}
		out += s
	}
	if !formulaOnly && !*multiple {
		s, err := e.listCasks(*prefix, *versions, headings)
		if err != nil {
			return err
		}
		out += s
	}
	_, err = io.WriteString(e.out, out)
	return err
}

func listConflicts(multiple, pinned, fullName, versions, caskOnly bool) error {
	for _, c := range []struct {
		a, b         bool
		aName, bName string
	}{
		{multiple, caskOnly, "--multiple", "--cask"},
		{multiple, pinned, "--multiple", "--pinned"},
		{fullName, versions, "--full-name", "--versions"},
		{fullName, multiple, "--full-name", "--multiple"},
		{fullName, pinned, "--full-name", "--pinned"},
	} {
		if c.a && c.b {
			return errors.New(c.aName + " and " + c.bName + " are mutually exclusive")
		}
	}
	return nil
}

func (e *env) listFormulae(prefix string, versions, multipleOnly, heading bool) (string, error) {
	if versions {
		kegs, err := e.kegs(prefix)
		if err != nil {
			return "", err
		}
		if multipleOnly {
			kegs = withSeveralVersions(kegs)
		}
		return formatVersions(kegs), nil
	}
	names, err := cellar.Prefix(prefix).Names()
	if err != nil {
		return "", err
	}
	if len(names) > 0 && heading {
		return "==> Formulae\n" + lines(names) + "\n", nil
	}
	return lines(names), nil
}

func (e *env) listCasks(prefix string, versions, heading bool) (string, error) {
	if versions {
		casks, err := caskroom.Installed(prefix)
		if err != nil {
			return "", err
		}
		var b strings.Builder
		for _, c := range casks {
			b.WriteString(c.Token + " " + c.Version + "\n")
		}
		return b.String(), nil
	}
	names, broken, err := caskroom.Names(prefix)
	if err != nil {
		return "", err
	}
	if len(broken) > 0 {
		ui.Warningf(e.err, "broken Caskroom symlinks: %s", strings.Join(broken, ", "))
	}
	if len(names) > 0 && heading {
		return "==> Casks\n" + lines(names), nil
	}
	return lines(names), nil
}

func formatVersions(kegs []cellar.Keg) string {
	var b strings.Builder
	for i, k := range kegs {
		if i == 0 || kegs[i-1].Name != k.Name {
			if i > 0 {
				b.WriteByte('\n')
			}
			b.WriteString(k.Name)
		}
		b.WriteString(" " + k.Version)
	}
	if len(kegs) > 0 {
		b.WriteByte('\n')
	}
	return b.String()
}

func withSeveralVersions(kegs []cellar.Keg) []cellar.Keg {
	var out []cellar.Keg
	for start := 0; start < len(kegs); {
		end := start
		for end < len(kegs) && kegs[end].Name == kegs[start].Name {
			end++
		}
		if end-start > 1 {
			out = append(out, kegs[start:end]...)
		}
		start = end
	}
	return out
}
