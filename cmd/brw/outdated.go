package main

import (
	"cmp"
	"context"
	"encoding/json"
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
	"github.com/jigsmiths/brw/internal/install"
	"github.com/jigsmiths/brw/internal/outdated"
	"github.com/jigsmiths/brw/internal/platform"
	"github.com/jigsmiths/brw/internal/tap"
	"github.com/jigsmiths/brw/internal/ui"
)

type outdatedJSON struct {
	Name              string   `json:"name"`
	InstalledVersions []string `json:"installed_versions"`
	CurrentVersion    string   `json:"current_version"`
	Pinned            bool     `json:"pinned"`
	PinnedVersion     *string  `json:"pinned_version"`
}

func outdatedCommand(e *env, args []string) error {
	fs := newFlagSet(e, "outdated")
	prefix := prefixFlag(e, fs)
	jsonVer := jsonFlag(fs, "v2")
	fetchHead := fs.Bool("fetch-HEAD", false, "fetch each HEAD formula's repository to see whether it is outdated")
	kinds := kindFlags(fs)
	var o outdated.CaskOptions
	fs.BoolVar(&o.Greedy, "greedy", false, "include casks that update themselves or are unversioned")
	fs.BoolVar(&o.GreedyLatest, "greedy-latest", false, "include unversioned casks")
	fs.BoolVar(&o.GreedyAutoUpdates, "greedy-auto-updates", false, "include casks that update themselves")
	names, err := parse(fs, args)
	if err != nil {
		return err
	}
	asJSON, err := jsonVer()
	if err != nil {
		return err
	}
	if asJSON == jsonV1 {
		return brewError("`brw outdated --json=v1` is no longer supported. Use brw outdated --json=v2 instead.")
	}
	formulaOnly, caskOnly, err := kinds()
	if err != nil {
		return err
	}
	e.autoUpdateTaps(context.Background(), *prefix)
	var named namedPackages
	if len(names) > 0 {
		if named, err = e.resolveNamedPackages(context.Background(), *prefix, uniqueLower(names), formulaOnly, caskOnly); err != nil {
			return err
		}
	}

	shared := *e
	shared.err = &lockedWriter{w: e.err}
	e = &shared
	var casks []outdated.Result
	var caskErr error
	var wg sync.WaitGroup
	if !formulaOnly {
		wg.Go(func() { casks, caskErr = e.outdatedCasks(*prefix, o) })
	}
	var formulae []outdated.Result
	if !caskOnly {
		formulae, err = e.outdatedFormulae(*prefix, *fetchHead)
	}
	wg.Wait()
	if err != nil {
		return err
	}
	if caskErr != nil {
		return caskErr
	}
	if len(names) > 0 {
		formulae, casks = named.only(formulae, casks)
	}

	if asJSON == jsonV2 {
		doc := struct {
			Formulae []outdatedJSON `json:"formulae"`
			Casks    []outdatedJSON `json:"casks"`
		}{Formulae: outdatedEntries(formulae), Casks: outdatedEntries(casks)}
		b, err := json.MarshalIndent(doc, "", "  ")
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(e.out, "%s\n", b)
		return named.status(err, len(formulae)+len(casks))
	}

	long := !e.quiet && (e.verbose || e.tty)
	var b strings.Builder
	for _, r := range formulae {
		b.WriteString(r.FullName)
		if long {
			current := r.CurrentVersion
			if r.NoNewerHead {
				current = "latest HEAD"
			}
			b.WriteString(" (" + strings.Join(r.InstalledVersions, ", ") + ") < " + current + pinnedAt(r))
		}
		b.WriteByte('\n')
	}
	for _, r := range casks {
		b.WriteString(r.Name)
		if long {
			b.WriteString(" (" + r.InstalledVersions[0] + ") != " + r.CurrentVersion + pinnedAt(r))
		}
		b.WriteByte('\n')
	}
	_, err = io.WriteString(e.out, b.String())
	return named.status(err, len(formulae)+len(casks))
}

type namedPackages struct {
	given           bool
	formulae, casks map[string]bool
}

func (e *env) resolveNamedPackages(ctx context.Context, prefix string, names []string, formulaOnly, caskOnly bool) (namedPackages, error) {
	n := namedPackages{given: true, formulae: map[string]bool{}, casks: map[string]bool{}}
	loc := locations{prefix: prefix, cellar: filepath.Join(prefix, "Cellar")}
	if caskOnly {
		if err := e.firstUnavailableCask(ctx, prefix, names); err != nil {
			return n, err
		}
	}
	for _, name := range names {
		if !caskOnly {
			wording := formulaOnlyMessage
			if !formulaOnly && strings.Contains(name, "/") {
				wording = formulaOrCaskWording
			}
			formulae, err := e.resolveFormulae(ctx, loc, []string{name}, wording, false)
			if err == nil {
				n.formulae[formulae[0].name] = true
				continue
			}
			if _, unavailable := errors.AsType[unavailableFormula](err); !unavailable || formulaOnly {
				return n, err
			}
			if casks, caskErr := e.resolveCasks(ctx, loc, []string{name}); caskErr == nil {
				n.casks[casks[0].Token] = true
				continue
			}
			return n, err
		}
		casks, err := e.resolveCasks(ctx, loc, []string{name})
		if err != nil {
			return n, err
		}
		n.casks[casks[0].Token] = true
	}
	return n, nil
}

func (n namedPackages) only(formulae, casks []outdated.Result) ([]outdated.Result, []outdated.Result) {
	keep := func(results []outdated.Result, names map[string]bool) []outdated.Result {
		return slices.DeleteFunc(slices.Clone(results), func(r outdated.Result) bool { return !names[r.Name] })
	}
	return keep(formulae, n.formulae), keep(casks, n.casks)
}

func (n namedPackages) status(err error, outdated int) error {
	if err != nil || !n.given || outdated == 0 {
		return err
	}
	return failedQuietly{}
}

func pinnedAt(r outdated.Result) string {
	if !r.Pinned {
		return ""
	}
	return " [pinned at " + r.PinnedVersion + "]"
}

func outdatedEntries(results []outdated.Result) []outdatedJSON {
	out := []outdatedJSON{}
	for _, r := range results {
		name := r.FullName
		if name == "" {
			name = r.Name
		}
		j := outdatedJSON{name, r.InstalledVersions, cmp.Or(r.JSONVersion, r.CurrentVersion), r.Pinned, nil}
		if r.Pinned {
			j.PinnedVersion = &r.PinnedVersion
		}
		out = append(out, j)
	}
	return out
}

type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

func (e *env) outdatedFormulae(prefix string, fetchHead bool) ([]outdated.Result, error) {
	kegs, err := e.kegs(prefix)
	if err != nil {
		return nil, err
	}
	idx, client, err := e.indexAndClient(context.Background(), prefix)
	if err != nil {
		return nil, err
	}
	e.warnOtherTap(idx, kegs, outdated.OtherTap(idx, kegs))
	return outdated.CheckWith(idx, cellar.Prefix(prefix), kegs, e.headOptions(client, fetchHead))
}

func (e *env) headOptions(client *api.Client, fetchHead bool) outdated.Options {
	heads := install.Heads{Cache: client.CacheDir, GitHubAPI: cmp.Or(e.githubAPI, tap.GitHubAPI)}
	return outdated.Options{FetchHead: fetchHead, Head: func(f *api.Formula, installed string, fetch bool) (outdated.HeadState, error) {
		return heads.Check(context.Background(), f, installed, fetch)
	}}
}

func (e *env) warnOtherTap(idx *api.Index, kegs []cellar.Keg, names []string) {
	var missing []string
	for _, name := range names {
		if err := tapFormulaError(idx, kegs, name); err != nil {
			ui.Warningf(e.err, "not checking %s: %v", name, err)
			continue
		}
		missing = append(missing, name)
	}
	if len(missing) > 0 {
		ui.Warningf(e.err, "not checking formulae from other taps: %s", strings.Join(missing, ", "))
	}
}

func tapFormulaError(idx *api.Index, kegs []cellar.Keg, rack string) error {
	var group []cellar.Keg
	for _, k := range kegs {
		if k.Name == rack {
			group = append(group, k)
		}
	}
	return idx.LoadError(outdated.KegTap(group) + "/" + rack)
}

func (e *env) outdatedCasks(prefix string, o outdated.CaskOptions) ([]outdated.Result, error) {
	installed, err := caskroom.Installed(prefix)
	if err != nil || len(installed) == 0 {
		return nil, err
	}
	idx, err := e.caskIndex(context.Background(), prefix)
	if err != nil {
		return nil, err
	}
	if o.Tag, err = platform.Tag(e.host); err != nil {
		return nil, err
	}
	setCaskMachine(&o, prefix)
	return outdated.CheckCasks(idx, prefix, installed, o)
}

func setCaskMachine(o *outdated.CaskOptions, prefix string) {
	o.GreedyTokens = strings.Fields(os.Getenv("HOMEBREW_UPGRADE_GREEDY_CASKS"))
	o.NoAutoUpdates = os.Getenv("HOMEBREW_NO_UPGRADE_AUTO_UPDATES_CASKS") != ""
	o.AppDir = func(token string) string { return caskroom.AppDir(prefix, token) }
	o.Bundle = outdated.ReadBundle
	o.Home, _ = os.UserHomeDir()
}
