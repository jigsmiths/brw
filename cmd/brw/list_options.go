package main

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jigsmiths/brw/internal/caskroom"
	"github.com/jigsmiths/brw/internal/cellar"
)

const optInstalledAsDependency = "--installed-as-dependency"

// The order is the one brew hands them to ls, whatever order they were typed in.
var lsFlags = []string{"-1", "-l", "-r", "-t"}

// The order is the one brew lists the statuses in.
var listFilters = []listFilter{
	{"--installed-on-request", "installed on request", func(onRequest, _ bool) bool { return onRequest }},
	{"--no-installed-on-request", "installed as dependency", func(onRequest, _ bool) bool { return !onRequest }},
	{"--poured-from-bottle", "poured from bottle", func(_, poured bool) bool { return poured }},
	{"--built-from-source", "built from source", func(_, poured bool) bool { return !poured }},
}

type listFilter struct {
	option, status string
	match          func(onRequest, poured bool) bool
}

func listOption(name string) string {
	switch name {
	case "formulae":
		name = "formula"
	case "casks":
		name = "cask"
	}
	if len(name) == 1 {
		return "-" + name
	}
	return "--" + name
}

// listConflictPairs are brew's conflicts for list in the order it declares them, the first match is the one reported.
func listConflictPairs() [][2]string {
	pairs := [][2]string{{"--formula", "--cask"}, {"--multiple", "--cask"}, {"--pinned", "--multiple"}}
	for _, f := range listFilters {
		for _, other := range []string{"--cask", "--versions", "--multiple", "--pinned", "-l"} {
			pairs = append(pairs, [2]string{other, f.option})
		}
	}
	for _, ls := range lsFlags {
		for _, other := range []string{"--versions", "--multiple", "--pinned"} {
			pairs = append(pairs, [2]string{other, ls})
		}
	}
	for _, other := range []string{"--versions", "--multiple", "--pinned", "-l", "-r", "-t"} {
		pairs = append(pairs, [2]string{"--full-name", other})
	}
	return pairs
}

func checkListOptions(set map[string]bool) error {
	if set[optInstalledAsDependency] {
		return brewError("Calling the `" + optInstalledAsDependency + "` switch is disabled! Use --no-installed-on-request instead.")
	}
	for _, pair := range listConflictPairs() {
		if set[pair[0]] && set[pair[1]] {
			return brewError("Invalid usage: Options " + pair[0] + " and " + pair[1] + " are mutually exclusive.")
		}
	}
	return nil
}

func activeFilters(set map[string]bool) []listFilter {
	return slices.DeleteFunc(slices.Clone(listFilters), func(f listFilter) bool { return !set[f.option] })
}

// Only ls flags and kinds take brew's shell fast path: flags as typed, columns on a terminal. Anything else gets a fixed order.
func lsPlan(args []string, set map[string]bool) (flags []string, fast bool) {
	var typed []string
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "-prefix" || a == "--prefix":
			i++
		case strings.HasPrefix(a, "-prefix=") || strings.HasPrefix(a, "--prefix="):
		case slices.Contains([]string{"--formula", "--formulae", "--cask", "--casks"}, a):
		case len(a) > 1 && a[0] == '-' && strings.Trim(a[1:], "1lrt") == "":
			for _, c := range a[1:] {
				typed = append(typed, "-"+string(c))
			}
		default:
			return slices.DeleteFunc(slices.Clone(lsFlags), func(f string) bool { return !set[f] }), false
		}
	}
	return typed, true
}

type filterEntry struct {
	name, full string
	kegs       []cellar.Keg
	mtime      time.Time
}

func (l *lister) filtered(filters []listFilter, names []string, set map[string]bool) error {
	if len(names) > 0 {
		quoted := make([]string, len(filters))
		for i, f := range filters {
			quoted[i] = "`" + f.option + "`"
		}
		return brewError("Invalid usage: Cannot use " + strings.Join(quoted, ", ") + " with formula arguments.")
	}
	kegs, err := l.e.kegs(l.prefix)
	if err != nil {
		return err
	}
	byName := map[string][]cellar.Keg{}
	for _, k := range kegs {
		byName[k.Name] = append(byName[k.Name], k)
	}
	var entries []filterEntry
	for _, name := range slices.Sorted(maps.Keys(byName)) {
		entry := filterEntry{name: name, full: fullRackName(byName[name], name), kegs: byName[name]}
		if fi, err := os.Stat(filepath.Join(l.prefix, "Cellar", name)); err == nil {
			entry.mtime = fi.ModTime()
		}
		entries = append(entries, entry)
	}
	switch {
	case set["-t"]:
		slices.SortStableFunc(entries, func(a, b filterEntry) int { return a.mtime.Compare(b.mtime) })
		slices.Reverse(entries)
	case set["--full-name"]:
		slices.SortStableFunc(entries, func(a, b filterEntry) int { return tapAndName(a.full, b.full) })
	}
	if set["-r"] {
		slices.Reverse(entries)
	}
	var out strings.Builder
	for _, entry := range entries {
		keg := cellar.Prefix(l.prefix).DefaultKeg(entry.kegs)
		onRequest := keg.Receipt != nil && keg.Receipt.InstalledOnRequest
		poured := keg.Receipt != nil && keg.Receipt.PouredFromBottle
		var statuses []string
		for _, f := range filters {
			if f.match(onRequest, poured) {
				statuses = append(statuses, f.status)
			}
		}
		if len(statuses) == 0 {
			continue
		}
		name := entry.name
		if set["--full-name"] {
			name = entry.full
		}
		if len(filters) > 1 {
			name += ": " + strings.Join(statuses, ", ")
		}
		out.WriteString(name + "\n")
	}
	_, err = l.e.out.Write([]byte(out.String()))
	return err
}

func (l *lister) ls(flags []string, headings, columns bool) error {
	args, environ := flags, os.Environ()
	if l.e.tty && columns {
		args = append([]string{"-Cq"}, flags...)
		if l.e.termWidth != nil {
			environ = append(environ, "COLUMNS="+strconv.Itoa(l.e.termWidth()))
		}
	}
	if !l.caskOnly {
		if err := l.lsDir(filepath.Join(l.prefix, "Cellar"), args, environ, "Formulae", headings); err != nil {
			return err
		}
	}
	if l.formulaOnly {
		return nil
	}
	if err := l.lsDir(filepath.Join(l.prefix, "Caskroom"), args, environ, "Casks", headings); err != nil {
		return err
	}
	_, broken, err := caskroom.Names(l.prefix)
	l.e.warnBrokenCasks(broken)
	return err
}

func (l *lister) lsDir(dir string, args, environ []string, title string, headings bool) error {
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return nil
	}
	cmd := exec.Command("ls", append(slices.Clone(args), dir)...)
	cmd.Env, cmd.Stderr = environ, l.e.err
	out, err := cmd.Output()
	if err != nil {
		return failedQuietly{}
	}
	text := strings.TrimRight(string(out), "\n")
	if text == "" {
		return nil
	}
	text += "\n"
	if headings {
		text = "==> " + title + "\n" + text
		if title == "Formulae" {
			text += "\n"
		}
	}
	_, err = l.e.out.Write([]byte(text))
	return err
}
