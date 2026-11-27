package poststep

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

// glob is brew's expand_path_glob: a path without wildcards is returned whether it is there or not.
func (r *runner) glob(s pathSpec) ([]string, error) {
	if s.Base == baseSearchPath || s.Base == baseDeprecatedPath {
		if s.Base == baseDeprecatedPath {
			r.warnOnce("Calling `base: :path` in an install steps block is deprecated! Use `base: :search_path` instead.")
		}
		return r.searchPath(r.expand(s.Path))
	}
	abs, err := r.resolve(s)
	if err != nil {
		return nil, err
	}
	return globPattern(abs), nil
}

const (
	baseSearchPath     = "search_path"
	baseDeprecatedPath = "path"
	globMagic          = "?*[{"
)

// searchPath lists the path under every directory of PATH, an empty entry meaning the working directory.
func (r *runner) searchPath(path string) ([]string, error) {
	dirs := strings.Split(os.Getenv("PATH"), string(os.PathListSeparator))
	for len(dirs) > 0 && dirs[len(dirs)-1] == "" {
		dirs = dirs[:len(dirs)-1]
	}
	var out []string
	for _, dir := range dirs {
		candidate := path
		if !filepath.IsAbs(path) {
			candidate = filepath.Join(dir, path)
		}
		if !strings.ContainsAny(candidate, globMagic) {
			out = append(out, candidate)
			continue
		}
		abs, err := filepath.Abs(candidate)
		if err != nil {
			return nil, err
		}
		out = append(out, globPattern(abs)...)
	}
	return out, nil
}

var warned sync.Map

// warnOnce is brew's opoo_once.
func (r *runner) warnOnce(message string) {
	if _, seen := warned.LoadOrStore(message, true); !seen {
		r.warnf("%s", message)
	}
}

// globPattern is Pathname.glob for an absolute pattern: braces first, then a walk that reads a directory only
// where a component has a wildcard. A name with a leading dot matches only a component that starts with a dot,
// `**/` stops at hidden directories and symlinks, a bare `**` is a `*`, and a trailing slash keeps the directories.
func globPattern(abs string) []string {
	if !strings.ContainsAny(abs, globMagic) {
		return []string{abs}
	}
	var out []string
	for _, pattern := range expandBraces(abs) {
		out = append(out, globWalk(pattern)...)
	}
	return out
}

// expandBraces expands {a,b} the way Ruby does, nested ones too; a backslash keeps the next character as it is.
func expandBraces(pattern string) []string {
	open, depth := -1, 0
	for i := 0; i < len(pattern); i++ {
		switch pattern[i] {
		case '\\':
			i++
		case '{':
			if depth == 0 {
				open = i
			}
			depth++
		case '}':
			if depth == 0 {
				continue
			}
			if depth--; depth > 0 {
				continue
			}
			var out []string
			for _, alt := range splitAlternatives(pattern[open+1 : i]) {
				out = append(out, expandBraces(pattern[:open]+alt+pattern[i+1:])...)
			}
			return out
		}
	}
	return []string{pattern}
}

func splitAlternatives(s string) []string {
	var alts []string
	start, depth := 0, 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case '{':
			depth++
		case '}':
			depth--
		case ',':
			if depth == 0 {
				alts = append(alts, s[start:i])
				start = i + 1
			}
		}
	}
	return append(alts, s[start:])
}

func globWalk(pattern string) []string {
	parts := strings.Split(pattern, "/")
	onlyDirs := len(parts) > 1 && parts[len(parts)-1] == ""
	if onlyDirs {
		parts = parts[:len(parts)-1]
	}
	w := &globWalker{parts: parts, onlyDirs: onlyDirs}
	root := ""
	if parts[0] == "" {
		root = "/"
	}
	w.walk(strings.TrimSuffix(root, "/"), 1)
	return w.out
}

type globWalker struct {
	parts    []string
	onlyDirs bool
	out      []string
}

func (w *globWalker) walk(dir string, i int) {
	if i == len(w.parts) {
		switch {
		case w.onlyDirs && isDir(dirOrRoot(dir)):
			w.out = append(w.out, dir+"/")
		case !w.onlyDirs:
			w.out = append(w.out, dir)
		}
		return
	}
	part := w.parts[i]
	recursive := part == "**" && (i+1 < len(w.parts) || w.onlyDirs)
	switch {
	case recursive:
		w.walk(dir, i+1)
		for _, e := range readNames(dir) {
			child := dir + "/" + e.Name()
			if !strings.HasPrefix(e.Name(), ".") && e.Type()&fs.ModeSymlink == 0 && e.IsDir() {
				w.walk(child, i)
			}
		}
	case !strings.ContainsAny(part, "*?[\\"):
		if child := dir + "/" + part; entryExists(child) {
			w.walk(child, i+1)
		}
	default:
		re := componentRegexp(part)
		if re == nil {
			return
		}
		names := readNames(dir)
		candidates := make([]string, 0, len(names)+1)
		if strings.HasPrefix(part, ".") {
			candidates = append(candidates, ".")
		}
		for _, e := range names {
			candidates = append(candidates, e.Name())
		}
		for _, name := range candidates {
			if strings.HasPrefix(name, ".") && !strings.HasPrefix(part, ".") {
				continue
			}
			if re.MatchString(name) {
				w.walk(dir+"/"+name, i+1)
			}
		}
	}
}

func dirOrRoot(dir string) string {
	if dir == "" {
		return "/"
	}
	return dir
}

func entryExists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func readNames(dir string) []fs.DirEntry {
	entries, _ := os.ReadDir(dirOrRoot(dir))
	return entries
}

// componentRegexp is fnmatch for one path component: * ? [set] [!set] and a backslash for a literal.
func componentRegexp(pattern string) *regexp.Regexp {
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(pattern); i++ {
		switch c := pattern[i]; c {
		case '*':
			b.WriteString(".*")
		case '?':
			b.WriteString(".")
		case '\\':
			if i+1 < len(pattern) {
				i++
			}
			b.WriteString(regexp.QuoteMeta(string(pattern[i])))
		case '[':
			end := strings.IndexByte(pattern[i+1:], ']')
			if end < 0 {
				b.WriteString(`\[`)
				continue
			}
			set := pattern[i+1 : i+1+end]
			if strings.HasPrefix(set, "!") {
				set = "^" + set[1:]
			}
			b.WriteString("[" + set + "]")
			i += end + 1
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	b.WriteString("$")
	re, err := regexp.Compile(b.String())
	if err != nil {
		return nil
	}
	return re
}
