package main

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/jigsmiths/brw/internal/cask"
)

type caskOptions struct {
	explicit  map[cask.DirKey]string
	languages []string
	force, adopt, skipBinaries, requireSHA,
	skipCaskDeps, asDependency bool
}

type caskFlags struct {
	dirs map[cask.DirKey]*string
}

const (
	optBinaries     = "binaries"
	optNoBinaries   = "no-binaries"
	optRequireSHA   = "require-sha"
	optSkipCaskDeps = "skip-cask-deps"
	optZap          = "zap"
	optLanguage     = "language"
)

// caskSwitchOrder is brew's declaration order, which decides which --formula conflict is reported first.
var caskSwitchOrder = []string{optBinaries, optRequireSHA, optSkipCaskDeps, optZap, optLanguage}

// --zap is accepted and ignored here: brew only acts on it in reinstall.
type caskSwitches struct {
	language string
}

func caskSwitchFlags(fs *flagSet) *caskSwitches {
	f := &caskSwitches{}
	fs.Bool(optBinaries, false, "link helper executables (the default)")
	fs.Bool(optNoBinaries, false, "do not link helper executables")
	fs.Bool(optRequireSHA, false, "refuse casks that have no checksum")
	fs.Bool(optSkipCaskDeps, false, "do not install cask dependencies")
	fs.Bool(optZap, false, "for reinstall, remove all files associated with a cask")
	fs.StringVar(&f.language, optLanguage, "", "comma-separated languages to prefer")
	return f
}

func (*caskSwitches) rejectWithFormula(fs *flagSet, formulaOnly bool) error {
	if !formulaOnly {
		return nil
	}
	set := map[string]bool{}
	fs.Visit(func(name string) { set[name] = true })
	for _, name := range caskSwitchOrder {
		if set[name] {
			return helpUsage{fs.name, "Options --formula and --" + name + " are mutually exclusive."}
		}
	}
	return nil
}

func (f *caskSwitches) apply(fs *flagSet, o *caskOptions) {
	for w := range strings.FieldsSeq(os.Getenv("HOMEBREW_CASK_OPTS")) {
		switch w {
		case "--" + optBinaries:
			o.skipBinaries = false
		case "--" + optNoBinaries:
			o.skipBinaries = true
		case "--" + optRequireSHA:
			o.requireSHA = true
		}
	}
	fs.Visit(func(name string) {
		switch name {
		case optBinaries:
			o.skipBinaries = false
		case optNoBinaries:
			o.skipBinaries = true
		case optRequireSHA:
			o.requireSHA = true
		case optSkipCaskDeps:
			o.skipCaskDeps = true
		case optLanguage:
			o.languages = slices.DeleteFunc(strings.Split(f.language, ","), func(l string) bool { return l == "" })
		}
	})
}

func flagName(key cask.DirKey) string { return strings.ReplaceAll(string(key), "_", "-") }

func caskDirFlags(fs *flagSet) caskFlags {
	f := caskFlags{dirs: map[cask.DirKey]*string{}}
	for _, key := range cask.DirKeys {
		f.dirs[key] = fs.String(flagName(key), "", "target location for "+string(key)+" (default: "+cask.DefaultDir(key, "~")+")")
	}
	return f
}

func (f caskFlags) options(fs *flagSet, home string) caskOptions {
	explicit := map[cask.DirKey]string{}
	fs.Visit(func(set string) {
		for key, value := range f.dirs {
			if set == flagName(key) {
				explicit[key] = cask.ExpandDir(*value, home)
			}
		}
	})
	return caskOptions{explicit: explicit}
}

func (f caskFlags) rejectWithFormula(fs *flagSet, formulaOnly bool) error {
	if !formulaOnly {
		return nil
	}
	var err error
	fs.Visit(func(set string) {
		for key := range f.dirs {
			if err == nil && set == flagName(key) {
				err = fmt.Errorf("Options --formula and --%s are mutually exclusive.", set) //nolint:staticcheck // matches brew's error text
			}
		}
	})
	return err
}

func caskEnvDirs(home string) map[cask.DirKey]string {
	return cask.DirsFromOptions(strings.Fields(os.Getenv("HOMEBREW_CASK_OPTS")), home)
}

func caskWhere(prefix, home string, explicit map[cask.DirKey]string) (cask.Where, cask.Config) {
	cfg := cask.Config{Languages: macLanguages(), Explicit: explicit, Env: caskEnvDirs(home)}
	return cask.NewWhere(prefix, "", home).WithConfig(cfg), cfg
}
