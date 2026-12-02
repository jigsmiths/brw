package main

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jigsmiths/brw/internal/caskroom"
	"github.com/jigsmiths/brw/internal/cellar"
	"github.com/jigsmiths/brw/internal/racks"
)

// unavailableName is brew's FormulaUnavailableError.
func (e *env) unavailableName(ctx context.Context, prefix, name string, formulaOnly bool) error {
	idx, err := e.index(ctx, prefix)
	if err != nil {
		idx = nil
	}
	wording := formulaOnlyMessage
	if !formulaOnly && strings.Contains(name, "/") {
		wording = formulaOrCaskWording
	}
	return unavailableFormula{name: name, hint: e.formulaHint(locations{prefix: prefix}, idx, name), wording: wording}
}

// lookupKind is what a command's flags let a name stand for.
type lookupKind int

const (
	lookupAny lookupKind = iota
	lookupFormula
	// lookupInstalledFormula is brew uninstall --formula, which names the keg of a bare name it cannot find.
	lookupInstalledFormula
)

func formulaLookup(formulaOnly bool) lookupKind {
	if formulaOnly {
		return lookupFormula
	}
	return lookupAny
}

// brewLookup rewrites the failures of racks, which commands raise for a name, in brew's wording.
func (e *env) brewLookup(ctx context.Context, prefix string, kind lookupKind, err error) error {
	if err == nil {
		return nil
	}
	if multi, ok := err.(interface{ Unwrap() []error }); ok {
		children := slices.Clone(multi.Unwrap())
		for i, c := range children {
			children[i] = e.brewLookup(ctx, prefix, kind, c)
		}
		return errors.Join(children...)
	}
	if un, ok := errors.AsType[*racks.UnavailableError](err); ok {
		if kind == lookupInstalledFormula && !strings.Contains(un.Name, "/") {
			return brewError("No such keg: " + filepath.Join(prefix, "Cellar", un.Name))
		}
		return e.unavailableName(ctx, prefix, un.Name, kind != lookupAny)
	}
	if noKeg, ok := errors.AsType[*racks.NoSuchKegError](err); ok {
		return brewError("No such keg: " + noKeg.Path)
	}
	return err
}

// requireFormula fails for a name that is neither installed nor a formula of the index.
func (e *env) requireFormula(ctx context.Context, prefix, name string, formulaOnly bool, kegs []cellar.Keg) error {
	if slices.ContainsFunc(kegs, func(k cellar.Keg) bool { return k.Name == name }) {
		return nil
	}
	idx, err := e.index(ctx, prefix)
	if err != nil {
		return err
	}
	if _, ok := idx.Lookup(name); ok || idx.LoadError(name) != nil {
		return nil
	}
	return e.unavailableName(ctx, prefix, name, formulaOnly)
}

// firstUnavailableCask is brew's error for the first token that no cask index or Caskroom knows.
// Without an index the check is skipped, so commands that work offline still do.
func (e *env) firstUnavailableCask(ctx context.Context, prefix string, tokens []string) error {
	idx, err := e.caskIndex(ctx, prefix)
	if err != nil {
		return nil
	}
	installed, err := caskroom.Installed(prefix)
	if err != nil {
		return err
	}
	for _, t := range tokens {
		t = strings.ToLower(t)
		if _, ok := idx.Lookup(t); ok {
			continue
		}
		if slices.ContainsFunc(installed, func(c caskroom.Cask) bool { return c.Token == caskToken(t) }) {
			continue
		}
		return e.unavailableCask(prefix, t)
	}
	return nil
}

// unavailableCask adds the hint for a tap-qualified token, as brew does.
func (e *env) unavailableCask(prefix, token string) error {
	return brewError(caskUnavailable(token).Error() + e.formulaHint(locations{prefix: prefix}, nil, token))
}
