// Package doctor runs read-only checks on a Homebrew prefix and words each warning as brew does.
package doctor

import "github.com/jigsmiths/brw/internal/cellar"

type Formula struct {
	FullName    string
	KegOnlyHere bool
	Declared    func() []string
}

type Env struct {
	Prefix  cellar.Prefix
	Kegs    []cellar.Keg
	Formula func(name, tap string) (Formula, bool)
}

type Check struct {
	Name       string
	NeedsIndex bool
	Run        func(Env) string
}
