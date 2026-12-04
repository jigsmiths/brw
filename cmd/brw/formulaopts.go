package main

import (
	"github.com/jigsmiths/brw/internal/install"
)

const (
	optAsDependency       = "as-dependency"
	optIgnoreDependencies = "ignore-dependencies"
	optOnlyDependencies   = "only-dependencies"
	optSwitchForceBottle  = "force-bottle"
	optIncludeTest        = "include-test"
	optSkipPostInstall    = "skip-post-install"
	optSkipLink           = "skip-link"
	optOverwrite          = "overwrite"
)

// formulaSwitchOrder is brew's declaration order, which decides which --cask conflict is reported first.
var formulaSwitchOrder = []string{
	optIgnoreDependencies, optOnlyDependencies, optSwitchForceBottle, optIncludeTest, optSkipPostInstall, optSkipLink, optOverwrite,
}

const ignoreDependenciesWarning = "`--ignore-dependencies` is an unsupported brw developer option!\n" +
	"Adjust your PATH to put any preferred versions of applications earlier in the\n" +
	"PATH rather than using this unsupported option!\n\n"

func formulaSwitchFlags(fs *flagSet) *install.Options {
	o := &install.Options{}
	fs.BoolVar(&o.AllAsDependency, optAsDependency, false, "install without marking as installed on request")
	fs.BoolVar(&o.IgnoreDependencies, optIgnoreDependencies, false, "skip installing any dependencies of any kind")
	fs.BoolVar(&o.OnlyDependencies, optOnlyDependencies, false, "install the dependencies but not the formula itself")
	fs.BoolVar(&o.ForceBottle, optSwitchForceBottle, false, "pour a bottle even if it would not normally be used")
	fs.BoolVar(&o.IncludeTest, optIncludeTest, false, "install testing dependencies")
	fs.BoolVar(&o.SkipPostInstall, optSkipPostInstall, false, "install but skip any post-install steps")
	fs.BoolVar(&o.SkipLink, optSkipLink, false, "install but skip linking the keg into the prefix")
	fs.BoolVar(&o.Overwrite, optOverwrite, false, "delete files that already exist in the prefix while linking")
	return o
}

func rejectFormulaSwitches(fs *flagSet, caskOnly bool) error {
	set := map[string]bool{}
	fs.Visit(func(name string) { set[name] = true })
	if caskOnly {
		for _, name := range formulaSwitchOrder {
			if set[name] {
				return helpUsage{fs.name, "Options --cask and --" + name + " are mutually exclusive."}
			}
		}
	}
	if set[optIgnoreDependencies] && set[optOnlyDependencies] {
		return helpUsage{fs.name, "Options --" + optIgnoreDependencies + " and --" + optOnlyDependencies + " are mutually exclusive."}
	}
	return nil
}
