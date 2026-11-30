package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/jigsmiths/brw/internal/api"
	"github.com/jigsmiths/brw/internal/caskroom"
	"github.com/jigsmiths/brw/internal/cellar"
	"github.com/jigsmiths/brw/internal/racks"
	"github.com/jigsmiths/brw/internal/ui"
)

const (
	coreFormulaTap = "homebrew/core"
	coreCaskTap    = "homebrew/cask"
)

type failedQuietly struct{}

func (failedQuietly) Error() string      { return "failed" }
func (failedQuietly) report(_ io.Writer) {}

type lister struct {
	e                     *env
	prefix                string
	formulaOnly, caskOnly bool

	once struct {
		index sync.Once
		idx   *api.Index
		err   error
	}
}

func (l *lister) loc() locations {
	return locations{prefix: l.prefix, cellar: filepath.Join(l.prefix, "Cellar")}
}

func (l *lister) formulaIndex() (*api.Index, error) {
	l.once.index.Do(func() { l.once.idx, l.once.err = l.e.index(context.Background(), l.prefix) })
	return l.once.idx, l.once.err
}

func (l *lister) finder() (racks.Finder, error) {
	kegs, err := l.e.kegs(l.prefix)
	if err != nil {
		return racks.Finder{}, err
	}
	return racks.Finder{Prefix: l.prefix, Kegs: kegs, Resolve: func(name string) (string, bool) {
		idx, err := l.formulaIndex()
		if err != nil {
			return name, false
		}
		f, ok := idx.Lookup(name)
		if !ok {
			return name, false
		}
		return f.Name, true
	}}, nil
}

func (l *lister) installedCasks() (map[string]caskroom.Cask, error) {
	casks, err := caskroom.Installed(l.prefix)
	if err != nil {
		return nil, err
	}
	out := make(map[string]caskroom.Cask, len(casks))
	for _, c := range casks {
		out[c.Token] = c
	}
	return out, nil
}

func (l *lister) existingRack(finder racks.Finder, name string) (string, bool) {
	name = strings.ToLower(name)
	if rack, err := finder.Find(name); err == nil {
		return rack, true
	}
	name = strings.TrimPrefix(name, coreFormulaTap+"/")
	if fi, err := os.Stat(filepath.Join(l.prefix, "Cellar", name)); err == nil && fi.IsDir() {
		return name, true
	}
	return "", false
}

func caskToken(name string) string { return name[strings.LastIndex(name, "/")+1:] }

func (l *lister) resolveCask(name string, installed map[string]caskroom.Cask) (string, *api.Cask, error) {
	token := caskToken(name)
	if _, ok := installed[token]; ok {
		return token, nil, nil
	}
	idx, err := l.e.caskIndex(context.Background(), l.prefix)
	if err != nil {
		return "", nil, err
	}
	if c, ok := idx.Lookup(name); ok {
		return token, c, nil
	}
	return "", nil, caskUnavailable(name)
}

func (l *lister) formulaMissing(name string, err error) error {
	if noKeg, ok := errors.AsType[*racks.NoSuchKegError](err); ok {
		return brewError("No such keg: " + noKeg.Path)
	}
	slash := strings.Contains(name, "/")
	if l.formulaOnly && !slash {
		return brewError("No such keg: " + filepath.Join(l.prefix, "Cellar", name))
	}
	wording := formulaOnlyMessage
	if !l.formulaOnly && slash {
		wording = formulaOrCaskWording
	}
	resolved, err := l.e.resolveFormulae(context.Background(), l.loc(), []string{name}, wording, false)
	if err != nil {
		return err
	}
	return brewError("No such keg: " + filepath.Join(l.prefix, "Cellar", resolved[0].name))
}

func (l *lister) files(names []string) error {
	finder, err := l.finder()
	if err != nil {
		return err
	}
	installed, err := l.installedCasks()
	if err != nil {
		return err
	}
	var kegs []cellar.Keg
	var tokens []string
	for _, name := range uniqueLower(names) {
		if !l.caskOnly {
			rack, err := finder.Find(name)
			if err == nil {
				if !l.formulaOnly {
					l.warnCaskConflict(name)
				}
				k := cellar.Prefix(l.prefix).DefaultKeg(finder.Installed(rack))
				if !slices.ContainsFunc(kegs, func(x cellar.Keg) bool { return x.Path == k.Path }) {
					kegs = append(kegs, k)
				}
				continue
			}
			if l.formulaOnly {
				return l.formulaMissing(name, err)
			}
			if token, _, caskErr := l.resolveCask(name, installed); caskErr == nil {
				tokens = appendNew(tokens, token)
				continue
			}
			return l.formulaMissing(name, err)
		}
		token, _, err := l.resolveCask(name, installed)
		if err != nil {
			return err
		}
		tokens = appendNew(tokens, token)
	}
	for _, k := range kegs {
		if err := printFiles(l.e.out, k.Path); err != nil {
			return err
		}
	}
	for _, t := range tokens {
		if _, ok := installed[t]; !ok {
			return brewError("Cask '" + t + "' is not installed.")
		}
	}
	for _, t := range tokens {
		if err := printFiles(l.e.out, filepath.Join(l.prefix, "Caskroom", t)); err != nil {
			return err
		}
	}
	return nil
}

func (l *lister) warnCaskConflict(name string) {
	if l.e.quiet {
		return
	}
	idx, err := l.e.caskIndex(context.Background(), l.prefix)
	if err != nil {
		return
	}
	if c, ok := idx.Lookup(name); ok && !slices.Contains(c.OldTokens, name) {
		ui.Warningf(l.e.err, "Treating %s as a formula. For the cask, use %s/%s or specify the `--cask` flag. To silence this message, use the `--formula` flag.", name, c.Tap, c.Token)
	}
}

func uniqueLower(names []string) []string {
	var out []string
	for _, n := range names {
		out = appendNew(out, strings.ToLower(n))
	}
	return out
}

func appendNew(list []string, s string) []string {
	if slices.Contains(list, s) {
		return list
	}
	return append(list, s)
}

func printFiles(w io.Writer, dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	entries, err := d.ReadDir(-1)
	_ = d.Close()
	if err != nil {
		return err
	}
	for _, ent := range entries {
		path := filepath.Join(dir, ent.Name())
		if ent.IsDir() {
			if err := printFiles(w, path); err != nil {
				return err
			}
			continue
		}
		if ent.Name() != ".DS_Store" {
			if _, err := fmt.Fprintln(w, path); err != nil {
				return err
			}
		}
	}
	return nil
}

func (l *lister) versionsOf(names []string, multipleOnly bool) error {
	failed := false
	if !l.caskOnly {
		finder, err := l.finder()
		if err != nil {
			return err
		}
		var found []string
		for _, n := range names {
			rack, ok := l.existingRack(finder, n)
			if !ok {
				failed = true
				continue
			}
			found = append(found, rack)
		}
		slices.Sort(found)
		for _, rack := range found {
			var versions []string
			for _, k := range finder.Installed(rack) {
				versions = append(versions, k.Version)
			}
			if multipleOnly && len(versions) < 2 {
				continue
			}
			if _, err := io.WriteString(l.e.out, rack+" "+strings.Join(versions, " ")+"\n"); err != nil {
				return err
			}
		}
	}
	if l.caskOnly {
		installed, err := l.installedCasks()
		if err != nil {
			return err
		}
		var tokens []string
		for _, n := range names {
			if _, ok := installed[n]; !ok {
				failed = true
				continue
			}
			tokens = appendNew(tokens, n)
		}
		for _, t := range tokens {
			if _, err := io.WriteString(l.e.out, t+" "+installed[t].Version+"\n"); err != nil {
				return err
			}
		}
	}
	if failed {
		return failedQuietly{}
	}
	return nil
}

func (l *lister) pinned(names []string, versions bool) error {
	var entries []string
	failed := false
	if len(names) == 0 {
		var err error
		if entries, err = l.allPinned(versions); err != nil {
			return err
		}
	} else {
		finder, err := l.finder()
		if err != nil {
			return err
		}
		for _, name := range names {
			entry, display := "", ""
			if !l.caskOnly {
				if rack, ok := l.existingRack(finder, name); ok {
					display = rack
					if v, ok := cellar.Prefix(l.prefix).Pinned(rack); ok {
						entry = pinEntry(rack, v, versions)
					}
				}
			}
			if !l.formulaOnly {
				token := caskToken(name)
				if _, err := os.Lstat(filepath.Join(l.prefix, "Caskroom", token)); err == nil {
					if display == "" {
						display = token
					}
					if v, ok := caskroom.Pinned(l.prefix, token); ok && entry == "" {
						entry = pinEntry(token, v, versions)
					}
				}
			}
			switch {
			case entry != "":
				entries = append(entries, entry)
			case display != "":
				ui.Warningf(l.e.err, "%s not pinned", display)
			default:
				failed = true
			}
		}
	}
	slices.SortStableFunc(entries, tapAndName)
	if _, err := io.WriteString(l.e.out, lines(entries)); err != nil {
		return err
	}
	if failed {
		return failedQuietly{}
	}
	return nil
}

func pinEntry(name, version string, versions bool) string {
	if versions {
		return name + " " + version
	}
	return name
}

func (l *lister) allPinned(versions bool) ([]string, error) {
	var entries []string
	if !l.caskOnly {
		names, err := cellar.Prefix(l.prefix).Names()
		if err != nil {
			return nil, err
		}
		for _, n := range names {
			if v, ok := cellar.Prefix(l.prefix).Pinned(n); ok {
				entries = append(entries, pinEntry(n, v, versions))
			}
		}
	}
	if !l.formulaOnly {
		tokens, _, err := caskroom.Names(l.prefix)
		if err != nil {
			return nil, err
		}
		for _, t := range tokens {
			if v, ok := caskroom.Pinned(l.prefix, t); ok {
				entries = append(entries, pinEntry(t, v, versions))
			}
		}
	}
	return entries, nil
}

func tapAndName(a, b string) int {
	aTap, bTap := strings.Contains(a, "/"), strings.Contains(b, "/")
	switch {
	case aTap && !bTap:
		return 1
	case !aTap && bTap:
		return -1
	}
	return strings.Compare(a, b)
}

func (l *lister) fullNames(names []string) error {
	var formulae, casks []string
	switch {
	case len(names) > 0 && !l.caskOnly:
		finder, err := l.finder()
		if err != nil {
			return err
		}
		for _, name := range uniqueLower(names) {
			if rack, err := finder.Find(name); err == nil {
				formulae = appendNew(formulae, fullRackName(finder.Installed(rack), rack))
				continue
			}
			resolved, err := l.e.resolveFormulae(context.Background(), l.loc(), []string{name}, formulaOnlyMessage, false)
			if err != nil {
				return err
			}
			full := resolved[0].name
			if resolved[0].f != nil {
				full = resolved[0].f.FullName
			}
			formulae = appendNew(formulae, full)
		}
	case len(names) == 0 && !l.caskOnly:
		var err error
		if formulae, err = l.installedFormulaNames(); err != nil {
			return err
		}
	}
	installed, err := l.installedCasks()
	if err != nil {
		return err
	}
	switch {
	case len(names) > 0 && l.caskOnly:
		for _, n := range uniqueLower(names) {
			token, c, err := l.resolveCask(n, installed)
			if err != nil {
				return err
			}
			tap := ""
			if c != nil {
				tap = c.Tap
			} else {
				tap = installed[token].Tap
			}
			casks = appendNew(casks, qualified(tap, coreCaskTap, token))
		}
	case len(names) == 0 && !l.formulaOnly:
		for _, c := range installed {
			casks = append(casks, qualified(c.Tap, coreCaskTap, c.Token))
		}
	}
	for _, group := range [][]string{formulae, casks} {
		slices.SortFunc(group, tapAndName)
		if _, err := io.WriteString(l.e.out, lines(group)); err != nil {
			return err
		}
	}
	return nil
}

func (l *lister) installedFormulaNames() ([]string, error) {
	names, err := cellar.Prefix(l.prefix).Names()
	if err != nil {
		return nil, err
	}
	kegs, err := l.e.kegs(l.prefix)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(names))
	for _, n := range names {
		mine := rackKegs(kegs, n)
		if len(mine) == 0 {
			continue
		}
		out = append(out, fullRackName(mine, n))
	}
	return out, nil
}

func fullRackName(kegs []cellar.Keg, rack string) string {
	var tap string
	if latest := cellar.Latest(kegs); latest.Receipt != nil {
		tap = latest.Receipt.Source.Tap
	}
	return qualified(tap, coreFormulaTap, rack)
}

func rackKegs(kegs []cellar.Keg, name string) []cellar.Keg {
	return slices.DeleteFunc(slices.Clone(kegs), func(k cellar.Keg) bool { return k.Name != name })
}

func qualified(tap, core, name string) string {
	if tap == "" || tap == core {
		return name
	}
	return tap + "/" + name
}
