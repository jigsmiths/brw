package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"slices"
	"strings"

	"github.com/jigsmiths/brw/internal/api"
	"github.com/jigsmiths/brw/internal/caskroom"
	"github.com/jigsmiths/brw/internal/cellar"
	"github.com/jigsmiths/brw/internal/info"
	"github.com/jigsmiths/brw/internal/outdated"
	"github.com/jigsmiths/brw/internal/tap"
)

func infoCommand(e *env, args []string) error {
	fs := newFlagSet(e, "info")
	prefix := prefixFlag(e, fs)
	jsonVer := jsonFlag(fs, "v1")
	installed := fs.Bool("installed", false, "print every installed formula (with --json)")
	kinds := kindFlags(fs)
	names, err := parse(fs, args)
	if err != nil {
		return err
	}
	asJSON, err := jsonVer()
	if err != nil {
		return err
	}
	formulaOnly, caskOnly, err := kinds()
	if err != nil {
		return err
	}
	if asJSON == jsonV1 {
		if caskOnly {
			return helpUsage{"info", "Cannot specify `--cask` when using `--json=v1`!"}
		}
		formulaOnly = true
	}
	if *installed && asJSON == jsonOff {
		return errors.New("info --installed without --json is not supported yet")
	}
	if len(names) == 0 && !*installed && asJSON == jsonOff {
		return e.printStatistics(*prefix)
	}
	if len(names) == 0 && !*installed {
		return errors.New("usage: brw info [--formula|--cask] [--json[=v1|v2]] [--installed] NAME [NAME ...]")
	}
	ctx := context.Background()
	kegs, err := e.kegs(*prefix)
	if err != nil {
		return err
	}
	var caskNames []string
	if *installed {
		names = nil
		if !caskOnly {
			names = installedFormulaNames(kegs)
		}
		if asJSON == jsonV2 && !formulaOnly {
			if caskNames, err = installedCaskNames(*prefix); err != nil {
				return err
			}
		}
	}

	found, err := e.lookupInfoItems(ctx, *prefix, kegs, names, formulaOnly || *installed, caskOnly, asJSON != jsonOff)
	if err != nil {
		return err
	}
	if len(caskNames) > 0 {
		installedCasks, err := e.lookupInfoItems(ctx, *prefix, kegs, caskNames, false, true, true)
		if err != nil {
			return err
		}
		found.items = append(found.items, installedCasks.items...)
		found.casks = installedCasks.casks
	}

	var formulae []*api.Formula
	var casks []*api.Cask
	for _, it := range found.items {
		if it.formula != nil {
			formulae = append(formulae, it.formula)
		} else {
			casks = append(casks, it.cask)
		}
	}
	var env info.Env
	if len(formulae) > 0 {
		stale, err := outdated.Check(found.idx, cellar.Prefix(*prefix), kegs)
		if err != nil {
			return err
		}
		env = info.Env{Index: found.idx, Host: e.host, Prefix: cellar.Prefix(*prefix), Kegs: kegs, Outdated: stale,
			TapRemote: func(name string) (string, string) {
				t := tap.Tap{Name: name, Dir: tap.Dir(*prefix, name)}
				return t.Remote(), t.Dir
			}}
	}

	var caskEnv info.CaskEnv
	if found.casks != nil {
		if caskEnv, err = e.caskInfoEnv(*prefix, found.casks, kegs); err != nil {
			return err
		}
	}
	if asJSON != jsonOff {
		return writeInfoJSON(e.out, found.client, formulae, casks, env, caskEnv, asJSON)
	}

	var b strings.Builder
	for i, it := range found.items {
		var text string
		if it.formula != nil {
			text, err = info.ShadowingText(it.formula, env, it.shadows)
		} else {
			text, err = info.CaskText(it.cask, caskEnv)
		}
		if err != nil {
			return err
		}
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(text)
	}
	_, err = io.WriteString(e.out, b.String())
	return err
}

func installedFormulaNames(kegs []cellar.Keg) []string {
	var names []string
	for _, k := range kegs {
		names = append(names, k.Name)
	}
	slices.Sort(names)
	return slices.Compact(names)
}

func installedCaskNames(prefix string) ([]string, error) {
	casks, err := caskroom.Installed(prefix)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, c := range casks {
		if c.Tap == "" || c.Tap == coreCaskTap {
			names = append(names, c.Token)
		} else {
			names = append(names, c.Tap+"/"+c.Token)
		}
	}
	slices.Sort(names)
	return names, nil
}

type infoItem struct {
	formula *api.Formula
	shadows string
	cask    *api.Cask
}

type infoLookup struct {
	items  []infoItem
	idx    *api.Index
	client *api.Client
	casks  *api.CaskIndex
}

func (e *env) lookupInfoItems(ctx context.Context, prefix string, kegs []cellar.Keg, names []string, formulaOnly, caskOnly, forJSON bool) (infoLookup, error) {
	var l infoLookup
	var err error
	if !caskOnly {
		if l.idx, l.client, err = e.indexAndClient(ctx, prefix); err != nil {
			return l, err
		}
	}
	for _, name := range names {
		if l.idx != nil {
			if f, ok := l.idx.Lookup(name); ok {
				it := infoItem{formula: f}
				if !strings.Contains(name, "/") {
					it.formula, it.shadows = installedResolution(l.idx, kegs, f)
				}
				if !formulaOnly {
					c, err := e.caskOverTapFormula(name, it.formula, func() (*api.CaskIndex, error) {
						if l.casks == nil {
							var err error
							l.casks, err = e.caskIndex(ctx, prefix)
							return l.casks, err
						}
						return l.casks, nil
					})
					if err != nil {
						return l, err
					}
					if c != nil {
						l.items = append(l.items, infoItem{cask: c})
						continue
					}
				}
				l.items = append(l.items, it)
				continue
			}
			if err := ambiguous(l.idx, name); err != nil {
				return l, err
			}
			if err := unreadable(l.idx, name); err != nil {
				return l, err
			}
		}
		if !formulaOnly {
			if l.casks == nil {
				if l.casks, err = e.caskIndex(ctx, prefix); err != nil {
					return l, err
				}
			}
			if c, ok := l.casks.Lookup(name); ok {
				l.items = append(l.items, infoItem{cask: c})
				continue
			}
			if err := untrustedCask(l.casks, name); err != nil {
				return l, err
			}
		}
		switch {
		case forJSON && caskOnly:
			return l, caskUnavailable(name)
		case forJSON:
			return l, unavailableFormula{name: name, hint: e.formulaHint(locations{prefix: prefix}, l.idx, name), wording: formulaOnlyMessage}
		case formulaOnly:
			return l, fmt.Errorf("no available formula with the name %q", name)
		case caskOnly:
			return l, fmt.Errorf("no available cask with the name %q", name)
		}
		return l, fmt.Errorf("no available formula or cask with the name %q", name)
	}
	return l, nil
}

func writeInfoJSON(w io.Writer, client *api.Client, formulae []*api.Formula, casks []*api.Cask, env info.Env, caskEnv info.CaskEnv, version jsonVersion) error {
	entries := []json.RawMessage{}
	caskEntries := []json.RawMessage{}
	for _, c := range casks {
		entry, err := info.CaskJSON(c, caskEnv)
		if err != nil {
			return err
		}
		caskEntries = append(caskEntries, entry)
	}
	for _, f := range formulae {
		raw, ok := env.Index.TapRaw(f.FullName)
		if !ok {
			var err error
			if raw, err = client.Raw(f.Name); err != nil {
				return err
			}
		}
		entry, err := info.JSON(raw, f, env)
		if err != nil {
			return err
		}
		entries = append(entries, entry)
	}
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if version == jsonV1 {
		return enc.Encode(entries)
	}
	return enc.Encode(struct {
		Formulae []json.RawMessage `json:"formulae"`
		Casks    []json.RawMessage `json:"casks"`
	}{entries, caskEntries})
}

func (e *env) caskInfoEnv(prefix string, casks *api.CaskIndex, kegs []cellar.Keg) (info.CaskEnv, error) {
	installed, err := caskroom.Installed(prefix)
	if err != nil {
		return info.CaskEnv{}, err
	}
	env := info.CaskEnv{Casks: casks, Host: e.host, Prefix: prefix, Installed: installed, Kegs: kegs}
	setCaskMachine(&env.Outdated, prefix)
	env.Home = env.Outdated.Home
	_, statErr := os.Stat(rosettaRuntime)
	env.Rosetta = statErr == nil
	return env, nil
}

// printStatistics prints nothing without a Cellar, as brew does.
func (e *env) printStatistics(prefix string) error {
	kegs, files, size, err := cellar.Prefix(prefix).Stats()
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(e.out, "%d %s, %s\n", kegs, plural(kegs, "keg", "kegs"), cellar.FormatAbv(files, size))
	return err
}

const rosettaRuntime = "/Library/Apple/usr/libexec/oah/libRosettaRuntime"
