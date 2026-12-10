package doctor

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jigsmiths/brw/internal/cellar"
)

const coreCaskTap = "homebrew/cask"

// Checks returns the checks in the order brew runs them: the slow ones last.
func Checks() []Check {
	return []Check{
		{Name: "check_for_unlinked_but_not_keg_only", NeedsIndex: true, Run: unlinkedKegs},
		{Name: "check_for_unreadable_installed_formula", Run: unreadableKegs},
		{Name: "check_for_broken_symlinks", Run: brokenSymlinks},
		{Name: "check_missing_deps", NeedsIndex: true, Run: missingDeps},
	}
}

// linkDirs are brew's Keg.prefix_subdirectories, minus libexec which is added only if present.
var linkDirs = []string{"bin", "etc", "include", "lib", "opt", "sbin", "share", "var/homebrew/linked"}

func indented(head string, items []string) string {
	var b strings.Builder
	b.WriteString(head)
	for _, it := range items {
		b.WriteString("  " + it + "\n")
	}
	return b.String()
}

func isDir(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

func racks(kegs []cellar.Keg) (names []string, byName map[string][]cellar.Keg) {
	byName = map[string][]cellar.Keg{}
	for _, k := range kegs {
		if strings.HasPrefix(k.Name, ".") {
			continue
		}
		if _, ok := byName[k.Name]; !ok {
			names = append(names, k.Name)
		}
		byName[k.Name] = append(byName[k.Name], k)
	}
	slices.Sort(names)
	return names, byName
}

func tapOf(k cellar.Keg) string {
	if k.Receipt == nil {
		return ""
	}
	return k.Receipt.Source.Tap
}

// identityKeg is Keg.from_rack: the linked keg, else the one opt names, else the latest.
func identityKeg(p cellar.Prefix, kegs []cellar.Keg) cellar.Keg {
	for _, k := range kegs {
		if p.Linked(k.Name, k.Version) {
			return k
		}
	}
	if v, ok := p.OptVersion(kegs[0].Name); ok {
		for _, k := range kegs {
			if k.Version == v {
				return k
			}
		}
	}
	return cellar.Latest(kegs)
}

// receiptKeg is Formula#any_installed_keg: the keg opt names, else the latest.
func receiptKeg(p cellar.Prefix, kegs []cellar.Keg) cellar.Keg {
	if v, ok := p.OptVersion(kegs[0].Name); ok {
		for _, k := range kegs {
			if k.Version == v {
				return k
			}
		}
	}
	return cellar.Latest(kegs)
}

func unlinkedKegs(env Env) string {
	names, byName := racks(env.Kegs)
	var unlinked []string
	for _, name := range names {
		if isDir(filepath.Join(string(env.Prefix), "var/homebrew/linked", name)) {
			continue
		}
		f, ok := env.Formula(name, tapOf(identityKeg(env.Prefix, byName[name])))
		if !ok || f.KegOnlyHere {
			continue
		}
		unlinked = append(unlinked, name)
	}
	if len(unlinked) == 0 {
		return ""
	}
	return "You have unlinked kegs in your Cellar.\n" +
		"Leaving kegs unlinked can lead to build-trouble and cause formulae that depend on\n" +
		"those kegs to fail to run properly once built.\n\n" +
		indented("Run `brw link` on these:\n", unlinked)
}

// Unlike brew, which loads each formula, this reports kegs whose receipt cannot be read.
func unreadableKegs(env Env) string {
	var bad []string
	for _, k := range env.Kegs {
		if k.ReceiptErr != nil {
			bad = append(bad, fmt.Sprintf("%s %s: %v", k.Name, k.Version, k.ReceiptErr))
		}
	}
	if len(bad) == 0 {
		return ""
	}
	return indented("Some installed formulae are not readable:\n", bad)
}

// brokenSymlinks does not descend into a link directory that is itself a symlink, as Ruby's Find does not.
func brokenSymlinks(env Env) string {
	prefix := string(env.Prefix)
	dirs := slices.Clone(linkDirs)
	if isDir(filepath.Join(prefix, "libexec")) {
		dirs = append(dirs, "libexec")
	}
	var broken []string
	for _, d := range dirs {
		root := filepath.Join(prefix, d)
		if fi, err := os.Lstat(root); err != nil || !fi.IsDir() {
			continue
		}
		_ = filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
			if err != nil || e.Type()&fs.ModeSymlink == 0 {
				return nil
			}
			if _, err := os.Stat(p); err != nil {
				broken = append(broken, p)
			}
			return nil
		})
	}
	if len(broken) == 0 {
		return ""
	}
	return indented("Broken symlinks were found:\n", broken) + "\nRemove them with `brw cleanup`\n"
}

type missing struct {
	name string
	deps []string
}

func installedFormula(prefix, fullName string) bool {
	short := fullName[strings.LastIndex(fullName, "/")+1:]
	return isDir(filepath.Join(prefix, "Cellar", short)) || isDir(filepath.Join(prefix, "opt", short))
}

func missingFormulaDeps(env Env) []missing {
	prefix := string(env.Prefix)
	names, byName := racks(env.Kegs)
	var out []missing
	for _, name := range names {
		kegs := byName[name]
		f, ok := env.Formula(name, tapOf(identityKeg(env.Prefix, kegs)))
		if !ok {
			continue
		}
		var deps []string
		if src := receiptKeg(env.Prefix, kegs); src.Receipt != nil && src.Receipt.RuntimeDependencies != nil {
			for _, d := range src.Receipt.RuntimeDependencies {
				deps = append(deps, d.FullName)
			}
		} else {
			deps = f.Declared()
		}
		var gone []string
		for _, d := range deps {
			if !installedFormula(prefix, d) {
				gone = append(gone, d)
			}
		}
		if len(gone) > 0 {
			out = append(out, missing{f.FullName, gone})
		}
	}
	return out
}

func missingCaskDeps(prefix string) []missing {
	entries, _ := os.ReadDir(filepath.Join(prefix, "Caskroom"))
	var out []missing
	for _, e := range entries {
		token := e.Name()
		if !e.IsDir() || strings.HasPrefix(token, ".") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(prefix, "Caskroom", token, ".metadata", "INSTALL_RECEIPT.json"))
		if err != nil {
			continue
		}
		var r struct {
			Source struct {
				Tap string `json:"tap"`
			} `json:"source"`
			RuntimeDependencies map[string][]struct {
				FullName string `json:"full_name"`
			} `json:"runtime_dependencies"`
		}
		if json.Unmarshal(b, &r) != nil {
			continue
		}
		var gone []string
		for kind, deps := range r.RuntimeDependencies {
			for _, d := range deps {
				if d.FullName == "" {
					continue
				}
				short := d.FullName[strings.LastIndex(d.FullName, "/")+1:]
				switch kind {
				case "cask":
					if isDir(filepath.Join(prefix, "Caskroom", short)) {
						continue
					}
				case "formula":
					if isDir(filepath.Join(prefix, "Cellar", short)) {
						continue
					}
				default:
					continue
				}
				gone = append(gone, d.FullName)
			}
		}
		if len(gone) == 0 {
			continue
		}
		slices.Sort(gone)
		full := token
		if r.Source.Tap != "" && r.Source.Tap != coreCaskTap {
			full = r.Source.Tap + "/" + token
		}
		out = append(out, missing{full, gone})
	}
	return out
}

func missingDeps(env Env) string {
	all := append(missingFormulaDeps(env), missingCaskDeps(string(env.Prefix))...)
	if len(all) == 0 {
		return ""
	}
	var lines, names []string
	for _, m := range all {
		lines = append(lines, m.name+": "+strings.Join(m.deps, " "))
		names = append(names, m.deps...)
	}
	slices.Sort(names)
	return indented("Some installed formulae or casks are missing dependencies:\n", lines) + "\n" +
		indented("You should `brw install` the missing dependencies:\n",
			[]string{"brw install --as-dependency " + strings.Join(slices.Compact(names), " ")})
}
