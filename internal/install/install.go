package install

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/jigsmiths/brw/internal/api"
	"github.com/jigsmiths/brw/internal/bottle"
	"github.com/jigsmiths/brw/internal/cellar"
	"github.com/jigsmiths/brw/internal/debrew"
	"github.com/jigsmiths/brw/internal/fsx"
	"github.com/jigsmiths/brw/internal/link"
	"github.com/jigsmiths/brw/internal/lock"
	"github.com/jigsmiths/brw/internal/poststep"
	"github.com/jigsmiths/brw/internal/rb"
	"github.com/jigsmiths/brw/internal/relocate"
	"github.com/jigsmiths/brw/internal/sbom"
	"github.com/jigsmiths/brw/internal/ui"
)

type Installer struct {
	Root    *fsx.Root
	Prefix  string
	Fetcher *bottle.Fetcher
	Linker  *link.Linker
	// Sign nil means relocate.Codesign on macOS and nothing elsewhere.
	Sign                    func(root *fsx.Root, keg string, files []string) error
	Now                     func() time.Time
	APIPath                 string
	Log                     io.Writer
	Stdin                   io.Reader
	Verbose, Debug, KeepTmp bool
	Quiet                   bool
	Debrew                  *debrew.Console
	OS                      string // runtime.GOOS if empty
	User                    string
	// SBOMCreator is such as "Tool: https://github.com/jigsmiths/brw@abc1234".
	SBOMCreator string

	// KeepGoing records a formula's failure in its Result and carries on.
	KeepGoing bool

	LoadSource func(f *api.Formula) (Source, error)
	Version    string
	BuiltOn    cellar.BuiltOn
	// MacVersion is such as "27.2".
	SDK, MacVersion string
	Sandbox         poststep.SandboxMode
	// Run nil runs commands for real.
	Run     RunFunc
	DepInfo func(fullName string) (pkgVersion, license, bottleURL, bottleSHA256 string)
	After   func(Item, Result)
}

var standardDirs = []string{"Cellar", "bin", "etc", "include", "lib", "sbin", "share", "opt", "var/homebrew/linked"}

func MakeStandardDirs(root *fsx.Root, goos string) error {
	dirs := standardDirs
	if goos == "darwin" {
		dirs = append(slices.Clone(dirs), "Frameworks")
	}
	for _, d := range dirs {
		if err := root.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	return nil
}

type Result struct {
	Name, Version string
	Size          string // such as "20 files, 1.3MB"
	Linked        bool
	LinkErr       error // does not fail the install
	// PostInstallErr leaves the keg in place.
	PostInstallErr error

	Upgraded    bool
	Reinstalled bool
	OldVersion  string
	Err         error // set only with KeepGoing
}

func (in *Installer) logf(format string, args ...any) {
	if in.Log != nil {
		_, _ = fmt.Fprintf(in.Log, format+"\n", args...)
	}
}

func (in *Installer) warnf(format string, args ...any) { ui.Warningf(in.Log, format, args...) }

// Install stops at the first failure unless KeepGoing is set; a link failure leaves the keg poured.
func (in *Installer) Install(ctx context.Context, plan *Plan) (results []Result, err error) {
	if len(plan.Items) == 0 {
		return nil, nil
	}
	unlock, err := in.lockAll(plan)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, unlock()) }()
	if err := MakeStandardDirs(in.Root, cmp.Or(in.OS, runtime.GOOS)); err != nil {
		return nil, err
	}

	var reqs []bottle.Request
	var names []string
	for _, it := range plan.Items {
		names = append(names, it.Formula.Name)
		if !it.Build {
			reqs = append(reqs, bottle.Request{Name: it.Formula.Name, PkgVersion: it.PkgVersion, Rebuild: it.Formula.Bottle.Stable.Rebuild, Tag: it.Tag, File: it.Bottle})
		}
	}
	in.logf("==> Fetching downloads for: %s", sentence(names))
	failed := map[string]error{}
	var fetched []bottle.Result
	if in.KeepGoing {
		var errs []error
		fetched, errs = in.Fetcher.FetchEach(ctx, reqs)
		for i, err := range errs {
			if err != nil {
				failed[reqs[i].Name] = err
			}
		}
	} else if fetched, err = in.Fetcher.FetchAll(ctx, reqs); err != nil {
		return nil, err
	}
	sources := map[string]buildSource{}
	for i, it := range plan.Items {
		f := it.Formula
		switch {
		case it.Head:
			h, err := in.fetchFormulaHead(ctx, f)
			if err != nil {
				if !in.KeepGoing {
					return nil, fmt.Errorf("%s: %w", f.FullName, err)
				}
				failed[f.Name] = err
				continue
			}
			sources[f.Name] = h
			plan.Items[i].PkgVersion = withRevision(h.headVersion(), f.Revision)
		case it.Build:
			var p string
			var err error
			if s := f.URLs.Stable; s.Strategy != "" {
				p, err = in.Fetcher.FetchPrivateSource(ctx, s.Strategy, f.Name, it.PkgVersion, s.URL, s.Checksum)
			} else {
				p, err = in.Fetcher.FetchSource(ctx, f.Name, it.PkgVersion, s.URL, s.Checksum)
			}
			if err != nil {
				if !in.KeepGoing {
					return nil, fmt.Errorf("%s: %w", f.FullName, err)
				}
				failed[f.Name] = err
				continue
			}
			sources[f.Name] = archive{url: f.URLs.Stable.URL, path: p}
		}
	}
	next := 0
	for _, it := range plan.Items {
		if err := ctx.Err(); err != nil {
			return results, err
		}
		var res bottle.Result
		if !it.Build {
			res = fetched[next]
			next++
		}
		var r Result
		err := failed[it.Formula.Name]
		if err == nil {
			if dep, ok := failedDependency(it, failed); ok {
				err = fmt.Errorf("skipped because %s failed", dep)
				failed[it.Formula.Name] = err
			}
		}
		switch {
		case err != nil:
		case it.Build:
			r, err = in.build(ctx, it, sources[it.Formula.Name])
		default:
			r, err = in.pour(it, res)
		}
		if err != nil {
			err = fmt.Errorf("%s: %w", it.Formula.Name, err)
			if !in.KeepGoing {
				return results, err
			}
			results = append(results, Result{Name: it.Formula.Name, Version: it.PkgVersion, Err: err})
			continue
		}
		results = append(results, r)
		if in.After != nil {
			in.After(it, r)
		}
	}
	return results, nil
}

func failedDependency(it Item, failed map[string]error) (name string, ok bool) {
	names := slices.Clone(it.BuildDeps)
	for _, d := range it.RuntimeDeps {
		names = append(names, d.FullName)
	}
	for _, n := range names {
		if n = path.Base(n); failed[n] != nil {
			return n, true
		}
	}
	return "", false
}

// lockAll is all or nothing, in name order; a plan without Locks locks its items.
func (in *Installer) lockAll(plan *Plan) (unlock func() error, err error) {
	names := slices.Clone(plan.Locks)
	if len(names) == 0 {
		for _, it := range plan.Items {
			names = append(names, it.Formula.Name)
		}
	}
	slices.Sort(names)
	var held []*lock.Lock
	release := func() error {
		var errs []error
		for _, l := range slices.Backward(held) {
			errs = append(errs, l.Release())
		}
		return errors.Join(errs...)
	}
	for _, name := range names {
		l, err := lock.Acquire(in.Root, name)
		if err != nil {
			return nil, errors.Join(err, release())
		}
		held = append(held, l)
	}
	return release, nil
}

func (in *Installer) pour(it Item, res bottle.Result) (result Result, err error) {
	f := it.Formula
	var old *oldKegs
	if len(it.Upgrade) > 0 {
		if old, err = in.leaveOldKegs(it); err != nil {
			return Result{}, err
		}
		defer func() {
			if err != nil {
				old.restore()
			} else {
				old.commit()
			}
		}()
	}
	in.logf("==> Pouring %s %s", f.Name, it.PkgVersion)

	dest := path.Join(fsx.Staging, randomID())
	defer func() {
		err = errors.Join(err, in.Root.RemoveAll(dest))
		_ = in.Root.Remove(fsx.Staging)
	}()
	if err := bottle.Extract(in.Root, res.Path, dest, f.Name, it.PkgVersion); err != nil {
		return Result{}, err
	}
	staged := path.Join(dest, f.Name, it.PkgVersion)

	pour := cellar.Pour{
		OnRequest: it.OnRequest, Time: in.now(), Aliases: f.Aliases, Stable: f.Versions.Stable,
		Scheme: f.VersionScheme, Tap: f.Tap, Path: in.APIPath, Arch: it.Arch,
	}
	if f.FromTap() {
		user, repo, _ := strings.Cut(f.Tap, "/")
		pour.Path = filepath.Join(in.Prefix, "Library", "Taps", user, "homebrew-"+repo, filepath.FromSlash(f.RubySourcePath))
		pour.TapGitHead = f.TapGitHead
	}
	receipt, err := cellar.NewPourReceipt(res.Tab, pour)
	if err != nil {
		return Result{}, err
	}
	data, err := receipt.Marshal()
	if err != nil {
		return Result{}, err
	}
	receiptPath := path.Join(staged, "INSTALL_RECEIPT.json")
	if in.exists(receiptPath) {
		// a bottle outside a registry carries its own tab
		err = in.Root.Replace(receiptPath, data)
	} else {
		err = in.Root.WriteFile(receiptPath, data, 0o644)
	}
	if err != nil {
		return Result{}, err
	}
	if err := in.relocate(it, staged, receipt); err != nil {
		return Result{}, err
	}
	if it.RuntimeDeps != nil {
		receipt.RuntimeDependencies = it.RuntimeDeps
		if data, err = receipt.Marshal(); err != nil {
			return Result{}, err
		}
		if err := in.Root.Replace(path.Join(staged, "INSTALL_RECEIPT.json"), data); err != nil {
			return Result{}, err
		}
	}
	if err := in.updateSBOM(staged, it, res, time.Unix(receipt.Time, 0)); err != nil {
		return Result{}, err
	}

	rack := path.Join("Cellar", f.Name)
	madeRack := !in.exists(rack)
	if err := in.Root.MkdirAll(rack, 0o755); err != nil {
		return Result{}, err
	}
	keg := path.Join(rack, it.PkgVersion)
	if err := in.Root.Rename(staged, keg); err != nil {
		if madeRack {
			_ = in.Root.Remove(rack)
		}
		return Result{}, err
	}

	return in.finish(it, keg, receipt.Aliases, old), nil
}

func (in *Installer) finish(it Item, keg string, aliases []string, old *oldKegs) Result {
	f := it.Formula
	result := Result{Name: f.Name, Version: it.PkgVersion}
	if old != nil {
		result.Upgraded, result.Reinstalled, result.OldVersion = !it.Reinstall, it.Reinstall, old.version
	}
	if abs, err := in.Root.Abs(keg); err == nil {
		result.Size, _ = cellar.Keg{Path: abs}.Abv()
		in.logf("    %s: %s", abs, result.Size)
	}
	k := link.Keg{Name: f.Name, Version: it.PkgVersion, Aliases: aliases}
	linker := in.Linker
	if it.Overwrite {
		overwriting := *in.Linker
		overwriting.Overwrite = true
		linker = &overwriting
	}
	if it.SkipLink && !in.Quiet {
		in.logf("==> Skipping 'link' on request\nYou can run it manually using:\n  brw link %s", f.FullName)
	}
	if !it.Link {
		result.LinkErr = linker.Optlink(k)
	} else if result.LinkErr = linker.Link(k); result.LinkErr == nil {
		result.Linked = true
	}
	if it.SkipPostInstall {
		if !in.Quiet {
			in.logf("==> Skipping 'post_install' on request\nYou can run it manually using:\n  brw postinstall %s", f.FullName)
		}
		return result
	}
	if err := in.restoreEtcVar(keg); err != nil {
		result.PostInstallErr = err
		return result
	}
	tapDefined := f.FromTap() && f.PostInstallDefined
	if len(f.PostInstallSteps) == 0 && !tapDefined {
		return result
	}
	in.logf("==> Running post_install for %s", f.Name)
	// brew makes libexec before any post_install, so steps can link into it.
	if err := in.Root.MkdirAll("libexec", 0o755); err != nil {
		result.PostInstallErr = err
		return result
	}
	pctx, err := in.postInstallContext(f, keg)
	if err != nil {
		result.PostInstallErr = err
		return result
	}
	if len(f.PostInstallSteps) > 0 {
		result.PostInstallErr = poststep.Run(context.Background(), pctx, f.PostInstallSteps)
	}
	if tapDefined && result.PostInstallErr == nil {
		result.PostInstallErr = in.tapPostInstall(f, pctx)
	}
	return result
}

func (in *Installer) postInstallNetwork(f *api.Formula) (bool, error) {
	formulaAllows := true
	if f.FromTap() && in.LoadSource != nil {
		src, err := in.LoadSource(f)
		if err != nil {
			return false, err
		}
		formulaAllows = src.Formula.NetworkAccessAllowed(rb.NetworkPostInstall)
	}
	return poststep.PostInstallNetworkAllowed(formulaAllows), nil
}

func (in *Installer) postInstallContext(f *api.Formula, keg string) (poststep.Context, error) {
	network, err := in.postInstallNetwork(f)
	if err != nil {
		return poststep.Context{}, err
	}
	goos := cmp.Or(in.OS, runtime.GOOS)
	home, _ := os.UserHomeDir()
	repository := filepath.Join(in.Prefix, "Homebrew")
	if in.Prefix == "/opt/homebrew" {
		repository = in.Prefix
	}
	cache := filepath.Dir(in.Fetcher.Dir)
	policy := poststep.NewSandboxPolicy(in.Prefix, cache, filepath.Join(home, "Library/Logs/Homebrew"), repository,
		[]string{poststep.UpgradeSafeExecutable(in.Prefix, cache), poststep.ChildCommand}, in.Stdin, in.Verbose, func(m string) { in.warnf("%s", m) })
	policy.NetworkAccess, policy.Debug = network, in.Debug
	return poststep.Context{
		Root: in.Root, Prefix: in.Prefix, Name: f.Name, Version: f.Versions.Stable, Keg: keg,
		OS: goos, User: in.User, Log: in.Log, Err: poststep.OrDiscard(in.Log),
		Host: poststep.CurrentHost(goos, home, in.MacVersion), Sandbox: in.Sandbox, SandboxPolicy: policy,
	}, nil
}

type oldKegs struct {
	version string
	restore func()
	commit  func()
}

// leaveOldKegs unlinks the old kegs; a reinstall also sets the keg in use aside.
func (in *Installer) leaveOldKegs(it Item) (*oldKegs, error) {
	f := it.Formula
	current := cellar.Prefix(in.Prefix).DefaultKeg(it.Upgrade)
	if it.Reinstall {
		in.logf("==> Reinstalling %s", f.Name)
	} else {
		in.logf("==> Upgrading %s", f.Name)
		in.logf("  %s -> %s", current.Version, it.PkgVersion)
	}
	keg := func(k cellar.Keg) link.Keg {
		lk := link.Keg{Name: k.Name, Version: k.Version}
		if k.Receipt != nil {
			lk.Aliases = k.Receipt.Aliases
		}
		return lk
	}
	relink := func() {
		if !it.Link {
			return
		}
		if err := in.Linker.Link(keg(current)); err != nil {
			ui.Errorf(in.Log, "could not link %s %s again: %v", f.Name, current.Version, err)
		}
	}
	for _, k := range it.Upgrade {
		if err := in.Linker.Unlink(keg(k)); err != nil {
			relink()
			return nil, fmt.Errorf("unlinking %s %s: %w", k.Name, k.Version, err)
		}
	}
	old := &oldKegs{version: current.Version, restore: relink, commit: func() {}}
	if !it.Reinstall {
		return old, nil
	}

	kegPath := path.Join("Cellar", f.Name, current.Version)
	backup := kegPath + ".reinstall"
	if in.exists(backup) {
		if err := in.Root.RemoveKeg(backup); err != nil {
			relink()
			return nil, fmt.Errorf("removing the old backup %s: %w", backup, err)
		}
	}
	if err := in.Root.Rename(kegPath, backup); err != nil {
		relink()
		return nil, fmt.Errorf("setting %s aside: %w", kegPath, err)
	}
	old.restore = func() {
		if err := in.Root.Rename(backup, kegPath); err != nil {
			ui.Errorf(in.Log, "could not put %s back: %v", kegPath, err)
			return
		}
		relink()
	}
	old.commit = func() {
		if err := in.Root.RemoveKeg(backup); err != nil {
			ui.Errorf(in.Log, "could not remove %s: %v; brw cleanup will", backup, err)
		}
	}
	return old, nil
}

// updateSBOM leaves a bottle without an SBOM, or with an unreadable one, as it is.
func (in *Installer) updateSBOM(staged string, it Item, res bottle.Result, when time.Time) error {
	file := path.Join(staged, sbom.File)
	data, err := in.Root.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	out, ok := sbom.Update(data, sbom.Params{
		Created: when, Creator: cmp.Or(in.SBOMCreator, "Tool: https://github.com/jigsmiths/brw"),
		Supplement: res.SBOMSupplement, Tag: it.HostTag,
	})
	if !ok {
		return nil
	}
	return in.Root.Replace(file, out)
}

func (in *Installer) now() time.Time {
	if in.Now != nil {
		return in.Now()
	}
	return time.Now()
}

func (in *Installer) exists(p string) bool {
	_, err := in.Root.Lstat(p)
	return err == nil
}

// relocate edits Mach-O files only when the bottle needs relocation.
func (in *Installer) relocate(it Item, staged string, r *cellar.Receipt) error {
	loc := relocate.ForPrefix(in.Prefix)
	var deps []string
	for _, d := range r.RuntimeDependencies {
		deps = append(deps, path.Base(d.FullName))
	}
	loc.OpenJDK = relocate.OpenJDK(deps)
	if _, err := relocate.Text(in.Root, staged, r.ChangedFiles, loc); err != nil {
		return err
	}
	if it.Bottle.Cellar == ":any_skip_relocation" {
		return nil
	}
	modified, err := relocate.MachO(in.Root, staged, r.LinkageFiles, loc)
	if err != nil || len(modified) == 0 {
		return err
	}
	sign := in.Sign
	if sign == nil {
		if runtime.GOOS != "darwin" {
			return nil
		}
		sign = relocate.Codesign
	}
	return in.reportSigning(sign(in.Root, staged, modified))
}

func (in *Installer) reportSigning(err error) error {
	var failures relocate.SignFailures
	if !errors.As(err, &failures) {
		return err
	}
	for _, f := range failures {
		in.logf("Error: %s", f)
	}
	return nil
}

// sentence: "a", "a and b", "a, b and c".
func sentence(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

func randomID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}
