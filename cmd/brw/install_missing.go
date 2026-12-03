package main

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jigsmiths/brw/internal/api"
	"github.com/jigsmiths/brw/internal/cellar"
	"github.com/jigsmiths/brw/internal/search"
	"github.com/jigsmiths/brw/internal/ui"
)

// reportMissing is brew's report_missing_package: it warns about the first name no formula or cask answers to
// and searches for similar ones, so the install stops there.
func (e *env) reportMissing(ctx context.Context, prefix, name string, formulaOnly, caskOnly bool) error {
	name = strings.ToLower(name)
	if name == "updog" {
		ui.Errorf(e.err, "What's updog?")
		return alreadyReported{}
	}
	var unavailable error
	if caskOnly {
		unavailable = e.unavailableCask(prefix, name)
	} else {
		unavailable = e.unavailableName(ctx, prefix, name, formulaOnly)
	}
	ui.Warningf(e.err, "%s", unavailable.Error())
	if strings.Contains(name, "/") {
		return alreadyReported{}
	}

	var kinds []string
	if !caskOnly {
		kinds = append(kinds, "formulae")
	}
	if !formulaOnly {
		kinds = append(kinds, "casks")
	}
	_, _ = fmt.Fprintf(e.out, "==> Searching for similarly named %s...\n", strings.Join(kinds, " and "))

	var formulae, casks []string
	if !caskOnly {
		idx, err := e.index(ctx, prefix)
		if err != nil {
			return err
		}
		racks, _ := cellar.Prefix(prefix).Names()
		shown := func(f *api.Formula) bool { return f.ForOS(e.host.OS) || slices.Contains(racks, f.Name) }
		if formulae, err = similarFormulae(idx, name, shown); err != nil {
			return err
		}
	}
	if !formulaOnly {
		idx, err := e.caskIndex(ctx, prefix)
		if err != nil {
			return err
		}
		if casks, err = similarCasks(idx, name); err != nil {
			return err
		}
	}
	if len(formulae) == 0 && len(casks) == 0 {
		return brewError("No " + strings.Join(kinds, " or ") + " found for " + name + ".")
	}
	var b strings.Builder
	if len(formulae) > 0 {
		b.WriteString("==> Formulae\n" + lines(formulae))
		fmt.Fprintf(&b, "\nTo install %s, run:\n  brw install %[1]s\n", formulae[0])
	}
	if len(formulae) > 0 && len(casks) > 0 {
		b.WriteByte('\n')
	}
	if len(casks) > 0 {
		b.WriteString("==> Casks\n" + lines(casks))
		fmt.Fprintf(&b, "\nTo install %s, run:\n  brw install --cask %[1]s\n", casks[0])
	}
	_, err := fmt.Fprint(e.out, b.String())
	if err != nil {
		return err
	}
	return alreadyReported{}
}

// similarFormulae is the name search plus brew's spelling suggestions, which follow the matches.
func similarFormulae(idx *api.Index, name string, shown func(*api.Formula) bool) ([]string, error) {
	names, err := search.Names(idx, name, shown)
	if err != nil {
		return nil, err
	}
	for _, s := range spellSuggestions(formulaDictionary(idx), name) {
		if f, ok := idx.Lookup(s); ok && shown(f) && !slices.Contains(names, f.FullName) {
			names = append(names, f.FullName)
		}
	}
	return names, nil
}

func similarCasks(idx *api.CaskIndex, name string) ([]string, error) {
	tokens, err := search.CaskTokens(idx, name)
	if err != nil {
		return nil, err
	}
	var dictionary []string
	for _, c := range idx.Casks() {
		dictionary = append(dictionary, c.Token)
	}
	slices.Sort(dictionary)
	tokens = append(tokens, spellSuggestions(dictionary, name)...)
	slices.Sort(tokens)
	return slices.Compact(tokens), nil
}
