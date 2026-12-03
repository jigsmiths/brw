package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jigsmiths/brw/internal/api"
	"github.com/jigsmiths/brw/internal/platform"
	"github.com/jigsmiths/brw/internal/tap"
	"github.com/jigsmiths/brw/internal/ui"
)

const (
	optUnbrewed        = "--unbrewed"
	optInstalled       = "--installed"
	optBuildFromSource = "--build-from-source"
	optForceBottle     = "--force-bottle"
	optBottleTag       = "--bottle-tag"
	optHead            = "--HEAD"
	optFormula         = "--formula"
	optCask            = "--cask"
	optOS              = "--os"
	optArch            = "--arch"
	downloadsDir       = "downloads"
	gitCacheSuffix     = "--git"
)

var prefixSpec = commandSpec{
	usage: "brw --prefix [--unbrewed] [--installed] [formula ...]",
	desc: `Display brw's install path. Default:

  - macOS ARM: /opt/homebrew
  - macOS Intel: /usr/local
  - Linux: /home/linuxbrew/.linuxbrew

If formula is provided, display the location where formula is or would be
installed.`,
	options: []optionSpec{
		{names: []string{optUnbrewed}, desc: "List files in brw's prefix not installed by brw."},
		{names: []string{optInstalled}, desc: "Outputs nothing and returns a failing status code if formula is not installed."},
	},
	conflicts: [][2]string{{optUnbrewed, optInstalled}},
}

var cellarSpec = commandSpec{
	usage: "brw --cellar [formula ...]",
	desc: `Display brw's Cellar path. Default: $(brw --prefix)/Cellar, or if that
directory doesn't exist, $(brw --repository)/Cellar.

If formula is provided, display the location in the Cellar where formula
would be installed, without any sort of versioned directory as the last path.`,
}

var caskroomSpec = commandSpec{
	usage: "brw --caskroom [cask ...]",
	desc: `Display brw's Caskroom path.

If cask is provided, display the location in the Caskroom where cask would
be installed, without any sort of versioned directory as the last path.`,
}

var cacheSpec = commandSpec{
	usage: "brw --cache [options] [formula|cask ...]",
	desc: `Display brw's download cache. See also $HOMEBREW_CACHE.

If a formula or cask is provided, display the file or directory used to
cache it.`,
	options: []optionSpec{
		{names: []string{optOS}, value: true, desc: "Show cache file for the given operating system. (Pass `all` to show cache files for all operating systems.)"},
		{names: []string{optArch}, value: true, desc: "Show cache file for the given CPU architecture. (Pass `all` to show cache files for all architectures.)"},
		{names: []string{optBuildFromSource, "-s"}, desc: "Show the cache file used when building from source."},
		{names: []string{optForceBottle}, desc: "Show the cache file used when pouring a bottle."},
		{names: []string{optBottleTag}, value: true, desc: "Show the cache file used when pouring a bottle for the given tag."},
		{names: []string{optHead}, desc: "Show the cache file used when building from HEAD."},
		{names: []string{optFormula, "--formulae"}, desc: "Only show cache files for formulae."},
		{names: []string{optCask, "--casks"}, desc: "Only show cache files for casks."},
	},
	conflicts: [][2]string{
		{optBuildFromSource, optForceBottle}, {optBuildFromSource, optBottleTag}, {optBuildFromSource, optHead}, {optBuildFromSource, optCask},
		{optForceBottle, optBottleTag}, {optForceBottle, optHead}, {optForceBottle, optCask},
		{optBottleTag, optHead}, {optBottleTag, optCask}, {optHead, optCask},
		{optFormula, optCask}, {optOS, optBottleTag}, {optArch, optBottleTag},
	},
}

func prefixCommand(e *env, args []string) error {
	p, done, err := prefixSpec.start(e, args)
	if done || err != nil {
		return err
	}
	loc := e.locations()
	if p.set[optInstalled] && len(p.named) == 0 {
		return invalidUsage{prefixSpec, "`--installed` requires a formula argument."}
	}
	if p.set[optUnbrewed] {
		if len(p.named) > 0 {
			return invalidUsage{prefixSpec, "`--unbrewed` does not take a formula argument."}
		}
		return e.unbrewed(loc)
	}
	if len(p.named) == 0 {
		return e.println(loc.prefix)
	}
	formulae, err := e.resolveFormulae(context.Background(), loc, p.named, formulaOnlyMessage, false)
	if err != nil {
		return err
	}
	var missing []string
	for _, f := range formulae {
		opt := filepath.Join(loc.prefix, "opt", f.name)
		if p.set[optInstalled] {
			if _, err := os.Stat(opt); err != nil {
				missing = append(missing, f.name)
				continue
			}
		}
		if err := e.println(opt); err != nil {
			return err
		}
	}
	if len(missing) > 0 {
		return brewError("The following formulae are not installed:\n" + strings.Join(missing, " "))
	}
	return nil
}

func cellarCommand(e *env, args []string) error {
	p, done, err := cellarSpec.start(e, args)
	if done || err != nil {
		return err
	}
	loc := e.locations()
	if len(p.named) == 0 {
		return e.println(loc.cellar)
	}
	formulae, err := e.resolveFormulae(context.Background(), loc, p.named, formulaOnlyMessage, false)
	if err != nil {
		return err
	}
	for _, f := range formulae {
		if err := e.println(filepath.Join(loc.cellar, f.name)); err != nil {
			return err
		}
	}
	return nil
}

func caskroomCommand(e *env, args []string) error {
	p, done, err := caskroomSpec.start(e, args)
	if done || err != nil {
		return err
	}
	loc := e.locations()
	if len(p.named) == 0 {
		return e.println(loc.caskroom)
	}
	casks, err := e.resolveCasks(context.Background(), loc, p.named)
	if err != nil {
		return err
	}
	for _, c := range casks {
		if err := e.println(filepath.Join(loc.caskroom, c.Token)); err != nil {
			return err
		}
	}
	return nil
}

func repositoryCommand(e *env, args []string) error {
	loc := e.locations()
	if len(args) == 0 {
		return e.println(loc.repository)
	}
	for _, name := range args {
		dir, err := tapPath(loc.library, name)
		if err != nil {
			return err
		}
		if err := e.println(dir); err != nil {
			return err
		}
	}
	return nil
}

// tapPath is brew's tap_path in --repository.sh.
func tapPath(library, name string) (string, error) {
	user, repo, ok := strings.Cut(strings.ToLower(name), "/")
	if !ok {
		return "", brewError("Invalid tap name: " + name)
	}
	for _, part := range []string{user, repo} {
		if part == "" || strings.Contains(part, "/") {
			return "", brewError("Invalid tap name: " + name)
		}
	}
	repo = strings.TrimPrefix(strings.TrimPrefix(repo, "homebrew-"), "linuxbrew-")
	return filepath.Join(library, "Taps", user, "homebrew-"+repo), nil
}

func tapsCommand(e *env, _ []string) error {
	return e.println(filepath.Join(e.locations().library, "Taps"))
}

func cacheCommand(e *env, args []string) error {
	p, done, err := cacheSpec.start(e, args)
	if done || err != nil {
		return err
	}
	loc := e.locations()
	if len(p.named) == 0 {
		return e.println(loc.cache)
	}
	if p.set[optOS] || p.set[optArch] {
		return brewError("brw --cache does not support --os or --arch")
	}
	ctx := context.Background()
	for _, name := range p.named {
		if err := e.printCache(ctx, loc, p, name); err != nil {
			return err
		}
	}
	return nil
}

func (e *env) printCache(ctx context.Context, loc locations, p parsedArgs, name string) error {
	if !p.set[optCask] {
		formulae, err := e.resolveFormulae(ctx, loc, []string{name}, formulaOrCaskMessage(p, name), true)
		if err == nil {
			return e.printFormulaOrCaskCache(ctx, loc, p, name, formulae[0])
		}
		var unavailable unavailableFormula
		if !errors.As(err, &unavailable) || p.set[optFormula] {
			return err
		}
		if casks, caskErr := e.resolveCasks(ctx, loc, []string{name}); caskErr == nil {
			return e.printCaskCache(ctx, loc, casks[0])
		}
		return err
	}
	casks, err := e.resolveCasks(ctx, loc, []string{name})
	if err != nil {
		return err
	}
	return e.printCaskCache(ctx, loc, casks[0])
}

func (e *env) printFormulaOrCaskCache(ctx context.Context, loc locations, p parsedArgs, name string, r resolvedFormula) error {
	if r.f == nil {
		return brewError("the formula " + name + " is not in the index, so brw cannot tell where its download is cached")
	}
	if !p.set[optFormula] {
		c, err := e.caskOverTapFormula(name, r.f, func() (*api.CaskIndex, error) { return e.caskIndex(ctx, loc.prefix) })
		if err != nil {
			return err
		}
		if c != nil {
			return e.printCaskCache(ctx, loc, c)
		}
	}
	return e.printFormulaCache(ctx, loc, p, r)
}

// brew words the error for a bare name as a formula one, and for a tap-qualified name as either.
func formulaOrCaskMessage(p parsedArgs, name string) unavailableWording {
	if p.set[optFormula] || !strings.Contains(name, "/") {
		return formulaOnlyMessage
	}
	return formulaOrCaskWording
}

func (e *env) printCaskCache(ctx context.Context, loc locations, c *api.Cask) error {
	if c.URL == "" {
		return brewError("Cask " + c.Token + " has no download URL.")
	}
	return e.println(downloadPath(loc.cache, c.URL, func() string { return resolveDownloadName(ctx, e.downloadClient(), c.URL) }))
}

func (e *env) printFormulaCache(ctx context.Context, loc locations, p parsedArgs, r resolvedFormula) error {
	f := r.f
	if p.set[optHead] {
		if f.URLs.Head.URL == "" {
			ui.Warningf(e.err, "No head is defined for %s.", f.FullName)
			return nil
		}
		return e.println(filepath.Join(loc.cache, f.Name+gitCacheSuffix))
	}
	tag, hostBottle := platform.Select(e.host, f.BottleTags())
	wantTag := p.value[optBottleTag]
	taggedBottle := wantTag != "" && slices.Contains(f.BottleTags(), wantTag)
	if !taggedBottle && (p.set[optBuildFromSource] || !hostBottle) {
		return e.printSourceCache(ctx, loc, f)
	}
	if wantTag != "" {
		if !taggedBottle {
			ui.Warningf(e.err, "Bottle for tag :%s is unavailable.", wantTag)
			return nil
		}
		tag = wantTag
	}
	file, err := e.bottleFile(ctx, r, tag)
	if err != nil {
		return err
	}
	name := f.Name + "--" + pkgVersionOf(f.Versions.Stable, f.Revision) + "." + tag + ".bottle"
	if f.Bottle.Stable.Rebuild > 0 {
		name += fmt.Sprintf(".%d", f.Bottle.Stable.Rebuild)
	}
	return e.println(downloadPath(loc.cache, file.URL, func() string { return name + ".tar.gz" }))
}

func (e *env) printSourceCache(ctx context.Context, loc locations, f *api.Formula) error {
	src := f.URLs.Stable.URL
	if src == "" {
		return brewError("Formula " + f.FullName + " has no stable URL.")
	}
	return e.println(downloadPath(loc.cache, src, func() string { return resolveDownloadName(ctx, e.downloadClient(), src) }))
}

func (e *env) bottleFile(ctx context.Context, r resolvedFormula, tag string) (api.BottleFile, error) {
	if r.f.Tap != "" && r.f.Tap != "homebrew/core" {
		return r.idx.TapBottle(r.f.FullName, tag)
	}
	client, err := e.apiClient()
	if err != nil {
		return api.BottleFile{}, err
	}
	if _, err := client.Formulae(ctx); err != nil {
		return api.BottleFile{}, err
	}
	files, err := client.Bottles(map[string]string{r.f.Name: tag})
	if err != nil {
		return api.BottleFile{}, err
	}
	return files[r.f.Name], nil
}

type unavailableWording int

const (
	formulaOnlyMessage unavailableWording = iota
	formulaOrCaskWording
)

// unavailableFormula is brew's FormulaUnavailableError, which carries the "Did you mean" hint.
type unavailableFormula struct {
	name, hint string
	wording    unavailableWording
}

func (u unavailableFormula) Error() string { return u.message() }

func (u unavailableFormula) message() string {
	what := "formula"
	if u.wording == formulaOrCaskWording {
		what = "formula or cask"
	}
	return "No available " + what + " with the name \"" + u.name + "\"." + u.hint
}

func (u unavailableFormula) report(w io.Writer) { ui.Error(w, u) }

type resolvedFormula struct {
	name string
	f    *api.Formula
	idx  *api.Index
}

// resolveFormulae names each formula. A caller that needs only the name (--prefix, --cellar) accepts a tap
// formula brw cannot parse, which brew can; one that needs the formula (needsFormula) gets the load error.
func (e *env) resolveFormulae(ctx context.Context, loc locations, names []string, wording unavailableWording, needsFormula bool) ([]resolvedFormula, error) {
	idx, idxErr := e.index(ctx, loc.prefix)
	out := make([]resolvedFormula, 0, len(names))
	for _, name := range names {
		if idx != nil {
			if f, ok := idx.Lookup(name); ok {
				out = append(out, resolvedFormula{name: f.Name, f: f, idx: idx})
				continue
			}
			if err := ambiguous(idx, name); err != nil {
				return nil, err
			}
			if err := unreadable(idx, name); err != nil {
				if needsFormula {
					return nil, err
				}
				out = append(out, resolvedFormula{name: name[strings.LastIndex(name, "/")+1:]})
				continue
			}
		}
		if rack, ok := installedRack(loc, name); ok {
			out = append(out, resolvedFormula{name: rack})
			continue
		}
		if idxErr != nil {
			return nil, idxErr
		}
		return nil, unavailableFormula{name: name, hint: e.formulaHint(loc, idx, name), wording: wording}
	}
	return out, nil
}

// installedRack finds a formula the index no longer knows through its opt link, as formula_path.sh does.
func installedRack(loc locations, name string) (string, bool) {
	if strings.Contains(name, "/") {
		return "", false
	}
	keg, err := filepath.EvalSymlinks(filepath.Join(loc.prefix, "opt", name))
	if err != nil {
		return "", false
	}
	rack := filepath.Dir(keg)
	if cellar, err := filepath.EvalSymlinks(loc.cellar); err != nil || filepath.Dir(rack) != cellar {
		return "", false
	}
	return filepath.Base(rack), true
}

// formulaDictionary is brew's Formula.names + Formula.full_names, the words its spelling suggestions draw on.
func formulaDictionary(idx *api.Index) []string {
	var bare, full []string
	for _, f := range idx.Formulae() {
		bare = append(bare, f.Name)
		if f.FullName != f.Name {
			full = append(full, f.FullName)
		}
	}
	slices.Sort(bare)
	return slices.Compact(slices.Concat(bare, full))
}

func (e *env) formulaHint(loc locations, idx *api.Index, name string) string {
	var hint string
	if idx != nil {
		if s := spellSuggestions(formulaDictionary(idx), name); len(s) > 0 {
			hint = " Did you mean " + orSentence(s) + "?"
		}
	}
	if parts := strings.Split(name, "/"); len(parts) == 3 {
		t := strings.ToLower(parts[0] + "/" + parts[1])
		if _, err := os.Stat(tap.Dir(loc.prefix, t)); errors.Is(err, fs.ErrNotExist) && t != coreFormulaTap {
			hint += "\nThis command requires the tap " + t + ".\nIf you trust this tap, tap it explicitly and then try again:\n  brw tap " + t
		}
	}
	return hint
}

// caskUnavailable is brew's CaskUnavailableError.
type caskUnavailable string

func (c caskUnavailable) Error() string {
	if strings.Contains(string(c), "/") {
		return "Cask '" + string(c) + "' is unavailable."
	}
	return "Cask '" + string(c) + "' is unavailable: No Cask with this name exists."
}

func (c caskUnavailable) report(w io.Writer) { ui.Error(w, c) }

func (e *env) resolveCasks(ctx context.Context, loc locations, tokens []string) ([]*api.Cask, error) {
	idx, err := e.caskIndex(ctx, loc.prefix)
	if err != nil {
		return nil, err
	}
	out := make([]*api.Cask, 0, len(tokens))
	for _, t := range tokens {
		c, ok := idx.Lookup(t)
		if !ok {
			return nil, caskUnavailable(t)
		}
		out = append(out, c)
	}
	return out, nil
}

// unbrewed lists files in the prefix that brew did not install, with brew's own exclusions.
func (e *env) unbrewed(loc locations) error {
	entries, err := os.ReadDir(loc.prefix)
	if err != nil {
		return err
	}
	skip := []string{"Library", "Cellar", "Caskroom", ".git", "etc", "var"}
	for _, dir := range []string{loc.cache, e.logsDir(), loc.repository} {
		if rel, err := filepath.Rel(loc.prefix, dir); err == nil {
			skip = append(skip, rel)
		}
	}
	var dirs []string
	for _, ent := range entries {
		if ent.IsDir() && !slices.Contains(skip, ent.Name()) {
			dirs = append(dirs, ent.Name())
		}
	}
	slices.Sort(dirs)
	findArgs := slices.Concat(dirs, []string{"-type", "f", "("})
	for _, f := range unbrewedExcludeFiles {
		findArgs = append(findArgs, "!", "-name", f)
	}
	for _, p := range unbrewedExcludePaths {
		findArgs = append(findArgs, "!", "-path", p)
	}
	findArgs = append(findArgs, ")")
	cmd := exec.Command("find", findArgs...)
	cmd.Dir = loc.prefix
	cmd.Stdout, cmd.Stderr = e.out, e.err
	return cmd.Run()
}

func (e *env) logsDir() string {
	if d := os.Getenv("HOMEBREW_LOGS"); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Library", "Logs", "Homebrew")
}

var unbrewedExcludeFiles = []string{".DS_Store"}

var unbrewedExcludePaths = []string{
	"*/.keepme", ".github/*", "bin/brew", "completions/zsh/_brew", "docs/*", "lib/gdk-pixbuf-2.0/*", "lib/gio/*",
	"lib/node_modules/*", "lib/python[23].[0-9]/*", "lib/python3.[0-9][0-9]/*", "lib/pypy/*", "lib/pypy3/*",
	"lib/ruby/gems/[12].*", "lib/ruby/site_ruby/[12].*", "lib/ruby/vendor_ruby/[12].*", "manpages/brew.1",
	"share/pypy/*", "share/pypy3/*", "share/info/dir", "share/man/whatis", "share/mime/*", "texlive/*",
}
