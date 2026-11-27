// Package poststep runs the post_install steps that the formula API lists,
// with the meaning brew gives them.
package poststep

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"

	"github.com/jigsmiths/brw/internal/fsx"
	"github.com/jigsmiths/brw/internal/sudo"
	"github.com/jigsmiths/brw/internal/ui"
)

type Context struct {
	Root    *fsx.Root
	Prefix  string // absolute
	Name    string
	Version string // without its revision
	Keg     string // relative to the prefix
	OS      string // darwin or linux
	User    string
	Log     io.Writer
	Err     io.Writer

	// Cask steps have their own bases in place of a formula's.
	Token  string
	Staged string // absolute
	Arch   string // arm or intel
	AppDir string

	// Scratch is Cask#temp: the directory behind the temp base and the backup markers.
	Scratch *Scratch

	Host

	Sandbox       SandboxMode
	SandboxPolicy SandboxPolicy

	Sudo   sudo.Runner
	Remove func(ctx context.Context, path string) error
}

func (c Context) cask() bool { return c.Token != "" }

type pathSpec struct {
	Base    string `json:"base"`
	Path    string `json:"path"`
	Formula string `json:"formula"`
}

type guard struct {
	pathSpec
	Condition string `json:"condition"`
	Value     string `json:"value"`
	ID        string `json:"id"`
}

type step struct {
	Type   string  `json:"type"`
	Guards []guard `json:"guards"`

	Path       *pathSpec  `json:"path"`
	Source     *pathSpec  `json:"source"`
	Target     *pathSpec  `json:"target"`
	Command    *pathSpec  `json:"command"`
	StdinPath  *pathSpec  `json:"stdin_path"`
	StdoutPath *pathSpec  `json:"stdout_path"`
	Chdir      *pathSpec  `json:"chdir"`
	Paths      []pathSpec `json:"paths"`

	MatchingCertificate *pathSpec `json:"matching_certificate"`
	Notices             []string  `json:"notices"`
	Name                string    `json:"name"`
	Match               string    `json:"match"`
	FailureMessage      string    `json:"failure_message"`
	Attempts            *int      `json:"attempts"`
	MustSucceed         bool      `json:"must_succeed"`

	Args []string          `json:"args"`
	Env  map[string]string `json:"env"`

	Permissions           string `json:"permissions"`
	Message               string `json:"message"`
	Using                 string `json:"using"`
	Locale                string `json:"locale"`
	Prefix                string `json:"prefix"`
	Suffix                string `json:"suffix"`
	SymlinkTargetContains string `json:"symlink_target_contains"`
	ContentContains       string `json:"content_contains"`

	Sudo sudoMode `json:"sudo"`

	Force          bool  `json:"force"`
	Recursive      bool  `json:"recursive"`
	NonRecursive   bool  `json:"non_recursive"`
	SourceGlob     bool  `json:"source_glob"`
	AllowFailure   bool  `json:"allow_failure"`
	SuppressStderr bool  `json:"suppress_stderr"`
	PrintStdout    bool  `json:"print_stdout"`
	Overwrite      *bool `json:"overwrite"`
	Uninstall      bool  `json:"uninstall"`

	Content *string `json:"content"`

	WritablePaths []pathSpec `json:"writable_paths"`
	NetworkAccess bool       `json:"network_access"`

	Before        string `json:"before"`
	After         string `json:"after"`
	Regexp        bool   `json:"regexp"`
	RegexpOptions int    `json:"regexp_options"`
	SkipAudit     bool   `json:"skip_audit"`
	FirstOnly     bool   `json:"first_only"`
	User          string `json:"user"`
	Group         string `json:"group"`
	ID            string `json:"id"`
	ResolveSource bool   `json:"resolve_source"`
	AbiVersion    string `json:"abi_version"`
}

type sudoMode int

const (
	sudoNever sudoMode = iota
	sudoAlways
	sudoIfNeeded
)

// UnmarshalJSON reads true and "if_needed"; brew treats any other value as no sudo.
func (m *sudoMode) UnmarshalJSON(b []byte) error {
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	switch v {
	case true:
		*m = sudoAlways
	case "if_needed":
		*m = sudoIfNeeded
	}
	return nil
}

// RequiresSudo mirrors brew's sudo_required? minus optional steps.
func RequiresSudo(steps []json.RawMessage) bool {
	for _, raw := range steps {
		var s step
		if json.Unmarshal(raw, &s) == nil && s.requiresSudo(false) {
			return true
		}
	}
	return false
}

var supported = []string{
	"mkdir", "mkdir_p", "touch", "symlink", "copy", "move", "remove", "link_dir", "link_children",
	"write", "warn", "set_permissions", "run", "init_data_dir", "terminate_process", "delete_keychain_certificate",
	"set_ownership", "inreplace", "change_dylib_id", "move_children", "move_contents", "install_gzipped_executable",
	"configure_gcc_runtime", "configure_glibc_runtime", "configure_clang_system", "configure_php",
	"bootstrap_cpython", "bootstrap_pypy", "compile_gsettings_schemas", "gio_querymodules",
	"gdk_pixbuf_query_loaders", "gtk_update_icon_cache", "update_mime_database", "update_desktop_database",
}

// Unsupported has no repeats.
func Unsupported(steps []json.RawMessage) []string {
	var out []string
	for _, raw := range steps {
		var s struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal(raw, &s); err != nil {
			s.Type = "unreadable step"
		}
		if !slices.Contains(supported, s.Type) && !slices.Contains(out, s.Type) {
			out = append(out, s.Type)
		}
	}
	return out
}

// stepFailure is raised by code that cannot return an error, such as template expansion, as brew's raise.
type stepFailure struct{ err error }

func (r *runner) fail(err error) { panic(stepFailure{err}) }

func attempt(f func() error) (err error) {
	defer func() {
		if p := recover(); p != nil {
			failure, ok := p.(stepFailure)
			if !ok {
				panic(p)
			}
			err = failure.err
		}
	}()
	return f()
}

func (r *runner) uninstallLink(s step) error {
	if s.Target == nil {
		return errors.New("the step has no path")
	}
	abs, err := r.resolve(*s.Target)
	if err != nil {
		return err
	}
	want := r.expand(s.Source.Path)
	if s.Source.Base != "relative" {
		if want, err = r.resolve(*s.Source); err != nil {
			return err
		}
	}
	if fi, err := os.Lstat(abs); err != nil || fi.Mode()&fs.ModeSymlink == 0 {
		return nil
	}
	got, err := r.readlink(s, abs)
	if err != nil || got != want {
		return nil
	}
	if r.needsSudo(s, filepath.Dir(abs)) {
		if r.c.Remove == nil {
			return errors.New("no way to remove a path with sudo")
		}
		return r.c.Remove(r.ctx, abs)
	}
	return r.removeAny(abs)
}

type runner struct {
	ctx    context.Context
	c      Context
	guards map[string]bool // answers by guard, kept for the whole run
}

func (r *runner) guardsMatch(s step) bool {
	for _, g := range s.Guards {
		key, _ := json.Marshal(g)
		matches, seen := r.guards[string(key)]
		if !seen {
			matches = r.guardMatches(g)
			r.guards[string(key)] = matches
		}
		if !matches {
			return false
		}
	}
	return true
}

func (r *runner) guardMatches(g guard) bool {
	switch g.Condition {
	case "":
		r.fail(missingKey("condition"))
	case "if_exists", "unless_exists":
		paths, err := r.glob(g.pathSpec)
		if err != nil {
			r.fail(err)
		}
		exists := slices.ContainsFunc(paths, pathExists)
		return exists == (g.Condition == "if_exists")
	case "on":
		if g.Value == "" {
			r.fail(missingKey("value"))
		}
		return (g.Value == "macos" && r.c.OS == "darwin") || (g.Value == "linux" && r.c.OS == "linux")
	}
	return false
}

var template = regexp.MustCompile(`\{\{([A-Za-z_][\w.]*)\}\}`)

// expand leaves unknown {{tokens}} as written.
func (r *runner) expand(s string) string {
	return template.ReplaceAllStringFunc(s, func(m string) string {
		if v, ok := r.token(m[2 : len(m)-2]); ok {
			return v
		}
		return m
	})
}

// token raises for a path token the context has no base for, as brew does; any other unknown token stays as written.
func (r *runner) token(name string) (string, bool) {
	c := r.c
	switch name {
	case "HOMEBREW_BREW_FILE":
		return filepath.Join(c.Prefix, "bin", "brew"), true
	case "HOMEBREW_PREFIX":
		return c.Prefix, true
	case "HOMEBREW_CELLAR":
		return filepath.Join(c.Prefix, "Cellar"), true
	case "formula_name", "name":
		return c.Name, true
	case "token":
		return c.Token, c.cask()
	case "arch":
		return c.Arch, c.cask()
	case "user":
		if c.User == "" {
			r.fail(missingKey("USER"))
		}
		return c.User, true
	case "version":
		return c.Version, c.Version != ""
	case "version.major":
		return strings.SplitN(c.Version, ".", 2)[0], c.Version != ""
	case "version.major_minor":
		parts := strings.SplitN(c.Version, ".", 3)
		return strings.Join(parts[:min(2, len(parts))], "."), c.Version != ""
	case "prefix", "opt_prefix", "bin", "sbin", "lib", "libexec", "share", "pkgshare", "var", "etc", "pkgetc", "staged_path",
		"appdir", "caskroom_path", "temp", "rack", "bash_completion", "zsh_completion", "fish_completion", "pwsh_completion":
		p, err := r.base(name, "")
		if err != nil {
			r.fail(err)
		}
		return p, true
	}
	return "", false
}

func (r *runner) base(name, formula string) (string, error) {
	c := r.c
	switch name {
	case "home":
		if c.Home == "" {
			return "", errors.New("the home directory is not known")
		}
		return c.Home, nil
	case "temp":
		if c.cask() {
			return r.caskTemp()
		}
		if c.Temp == "" {
			return "", errors.New("the temporary directory is not known")
		}
		return c.Temp, nil
	case "homebrew_prefix":
		return c.Prefix, nil
	case "formula_pkgetc", "formula_opt_prefix":
		if formula == "" {
			return "", errors.New("missing formula for install step base")
		}
		if name == "formula_pkgetc" {
			return filepath.Join(c.Prefix, "etc", nameFromFullName(formula)), nil
		}
		return filepath.Join(c.Prefix, "opt", nameFromFullName(formula)), nil
	}
	if c.cask() {
		switch name {
		case "staged_path":
			return c.Staged, nil
		case "caskroom_path":
			return filepath.Join(c.Prefix, "Caskroom", c.Token), nil
		}
		if dir, ok := r.configDir(name); ok {
			return dir, nil
		}
		return "", fmt.Errorf("unknown install step base: %s", name)
	}
	keg := filepath.Join(c.Prefix, c.Keg)
	switch name {
	case "var", "etc":
		return filepath.Join(c.Prefix, name), nil
	case "pkgetc":
		return filepath.Join(c.Prefix, "etc", c.Name), nil
	case "opt_prefix":
		return filepath.Join(c.Prefix, "opt", c.Name), nil
	case "rack":
		return filepath.Join(c.Prefix, "Cellar", c.Name), nil
	case "prefix":
		return keg, nil
	case "bin", "sbin", "lib", "libexec", "share", "include":
		return filepath.Join(keg, name), nil
	case "pkgshare":
		return filepath.Join(keg, "share", c.Name), nil
	case "frameworks":
		return filepath.Join(keg, "Frameworks"), nil
	case "bash_completion":
		return filepath.Join(keg, "etc", "bash_completion.d"), nil
	case "zsh_completion":
		return filepath.Join(keg, "share", "zsh", "site-functions"), nil
	case "fish_completion":
		return filepath.Join(keg, "share", "fish", "vendor_completions.d"), nil
	case "pwsh_completion":
		return filepath.Join(keg, "share", "pwsh", "completions"), nil
	}
	return "", fmt.Errorf("unknown install step base: %s", name)
}

// expandPath is Pathname#expand_path.
func (r *runner) expandPath(p string) (string, error) {
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, err := r.base("home", "")
		if err != nil {
			return "", err
		}
		return filepath.Join(home, p[1:]), nil
	}
	if strings.HasPrefix(p, "~") {
		name, rest, _ := strings.Cut(p[1:], "/")
		account, err := user.Lookup(name)
		if err != nil {
			return "", fmt.Errorf("user %s doesn't exist", name)
		}
		return filepath.Join(account.HomeDir, rest), nil
	}
	return filepath.Abs(p)
}

func (r *runner) tempDir() string { return r.c.Temp }

func (r *runner) configDir(name string) (string, bool) {
	prefix := r.c.Prefix
	switch name {
	case "appdir":
		return r.c.AppDir, r.c.AppDir != ""
	case "keyboard_layoutdir":
		return keyboardLayoutDir, true
	case "binarydir":
		return filepath.Join(prefix, "bin"), true
	case "manpagedir":
		return filepath.Join(prefix, "share/man"), true
	case "bash_completion":
		return filepath.Join(prefix, "etc/bash_completion.d"), true
	case "zsh_completion":
		return filepath.Join(prefix, "share/zsh/site-functions"), true
	case "fish_completion":
		return filepath.Join(prefix, "share/fish/vendor_completions.d"), true
	case "pwsh_completion":
		return filepath.Join(prefix, "share/pwsh/completions"), true
	}
	home, err := r.base("home", "")
	if err != nil {
		return "", false
	}
	sub, ok := defaultDirs[name]
	return filepath.Join(home, sub), ok
}

const keyboardLayoutDir = "/Library/Keyboard Layouts"

var defaultDirs = map[string]string{
	"appimagedir":          "Applications",
	"colorpickerdir":       "Library/ColorPickers",
	"prefpanedir":          "Library/PreferencePanes",
	"qlplugindir":          "Library/QuickLook",
	"mdimporterdir":        "Library/Spotlight",
	"dictionarydir":        "Library/Dictionaries",
	"fontdir":              "Library/Fonts",
	"servicedir":           "Library/Services",
	"input_methoddir":      "Library/Input Methods",
	"internet_plugindir":   "Library/Internet Plug-Ins",
	"audio_unit_plugindir": "Library/Audio/Plug-Ins/Components",
	"vst_plugindir":        "Library/Audio/Plug-Ins/VST",
	"vst3_plugindir":       "Library/Audio/Plug-Ins/VST3",
	"screen_saverdir":      "Library/Screen Savers",
}

func (r *runner) resolve(s pathSpec) (string, error) {
	p := r.expand(s.Path)
	switch s.Base {
	case "", "absolute":
		return r.expandPath(p)
	case "relative":
		return filepath.Abs(p)
	}
	root, err := r.base(s.Base, s.Formula)
	if err != nil {
		return "", err
	}
	if filepath.IsAbs(p) {
		return p, nil
	}
	return filepath.Join(root, p), nil
}

func (r *runner) target(s *pathSpec) (string, error) {
	if s == nil {
		return "", errors.New("the step has no path")
	}
	return r.resolve(*s)
}

func (r *runner) logf(format string, args ...any) {
	if r.c.Log != nil {
		_, _ = fmt.Fprintf(r.c.Log, format+"\n", args...)
	}
}

// subject is what brew prints for the formula or cask the steps belong to.
func (r *runner) subject() string {
	if r.c.cask() {
		return r.c.Token
	}
	return r.c.Name
}

// warnf is brew's opoo.
func (r *runner) warnf(format string, args ...any) { ui.Warningf(r.c.Err, format, args...) }

func (r *runner) do(s step) error {
	switch s.Type {
	case "mkdir_p":
		abs, err := r.target(s.Path)
		if err != nil {
			return err
		}
		return r.mkdirAll(abs)
	case "mkdir":
		abs, err := r.target(s.Path)
		if err != nil {
			return err
		}
		return r.mkdir(abs)
	case "touch":
		abs, err := r.target(s.Path)
		if err != nil {
			return err
		}
		return r.touchAt(abs)
	case "symlink":
		return r.symlink(s)
	case "remove":
		return r.remove(s)
	case "copy":
		return r.copy(s)
	case "move":
		return r.move(s)
	case "link_dir":
		return r.linkDir(s)
	case "link_children":
		return r.linkChildren(s)
	case "write":
		return r.write(s)
	case "warn":
		r.warnf("%s", r.expand(s.Message))
		return nil
	case "set_permissions":
		return r.setPermissions(s)
	case "run":
		return r.run(s)
	case "init_data_dir":
		return r.initDataDir(s)
	case "terminate_process":
		return r.terminateProcess(s)
	case "delete_keychain_certificate":
		return r.deleteKeychainCertificate(s)
	case "set_ownership":
		return r.setOwnership(s)
	case "inreplace":
		return r.inreplace(s)
	case "change_dylib_id":
		return r.changeDylibID(s)
	case "move_children", "move_contents":
		return r.moveContents(s)
	case "install_gzipped_executable":
		return r.installGzippedExecutable(s)
	case "configure_gcc_runtime":
		return r.configureGCCRuntime()
	case "configure_glibc_runtime":
		return r.configureGlibcRuntime()
	case "configure_clang_system":
		return r.configureClangSystem()
	case "configure_php":
		return r.configurePHP()
	case "bootstrap_cpython":
		return r.bootstrapCPython()
	case "bootstrap_pypy":
		return r.bootstrapPyPy(s.AbiVersion)
	case "compile_gsettings_schemas":
		return r.pathTool(s, "glib", "glib-compile-schemas")
	case "gio_querymodules":
		return r.pathTool(s, "glib", "gio-querymodules")
	case "update_mime_database":
		return r.pathTool(s, "shared-mime-info", "update-mime-database")
	case "update_desktop_database":
		return r.pathTool(s, "desktop-file-utils", "update-desktop-database")
	case "gdk_pixbuf_query_loaders":
		return r.formulaTool("gdk-pixbuf", "gdk-pixbuf-query-loaders", "--update-cache")
	case "gtk_update_icon_cache":
		dir, err := r.target(s.Path)
		if err != nil {
			return err
		}
		if r.anyVersionInstalled("gtk4") {
			return r.formulaTool("gtk4", "gtk4-update-icon-cache", "-q", "-t", "-f", dir)
		}
		return r.formulaTool("gtk+3", "gtk3-update-icon-cache", "-q", "-t", "-f", dir)
	}
	return fmt.Errorf("unsupported step %q", s.Type)
}

func (r *runner) remove(s step) error {
	for _, spec := range s.Paths {
		matches, err := r.glob(spec)
		if err != nil {
			return err
		}
		for _, abs := range matches {
			if s.SymlinkTargetContains != "" && !r.linksToSomethingContaining(s, abs) {
				continue
			}
			if s.ContentContains != "" && !r.readableFileContaining(abs, s.ContentContains) {
				continue
			}
			if err := r.removePath(s, abs); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *runner) linksToSomethingContaining(s step, abs string) bool {
	if !isSymlink(abs) {
		return false
	}
	target, err := r.readlink(s, abs)
	if err != nil {
		r.fail(rubyErr(err, "rb_readlink", abs))
	}
	return strings.Contains(target, s.SymlinkTargetContains)
}

func (r *runner) readableFileContaining(abs, text string) bool {
	fi, err := os.Stat(abs)
	if err != nil || !fi.Mode().IsRegular() || syscall.Access(abs, accessRead) != nil {
		return false
	}
	b, err := os.ReadFile(abs)
	if err != nil {
		r.fail(rubyErr(err, "rb_sysopen", abs))
	}
	return strings.Contains(string(b), text)
}

func (r *runner) removePath(s step, abs string) error {
	switch {
	case r.needsSudo(s, filepath.Dir(abs)):
		if _, err := os.Lstat(abs); err != nil {
			return nil
		}
		if r.c.Remove == nil {
			return errors.New("no way to remove a path with sudo")
		}
		return r.c.Remove(r.ctx, abs)
	case s.Recursive:
		r.rmRF(abs)
	default:
		r.rmF(abs)
	}
	return nil
}

// destination is where a step's source ends up: inside the target when that is a directory.
func destination(source, target string) string {
	if isDir(target) {
		return filepath.Join(target, filepath.Base(source))
	}
	return target
}

func (r *runner) sourceFor(s step) (string, error) {
	if s.Source == nil {
		return "", missingKey("source")
	}
	source, err := r.resolve(*s.Source)
	if err != nil || !s.SourceGlob {
		return source, err
	}
	matches, err := r.glob(*s.Source)
	if err != nil {
		return "", err
	}
	matches = slices.DeleteFunc(matches, func(p string) bool { _, err := os.Lstat(p); return err != nil })
	matches = slices.Compact(matches)
	if len(matches) != 1 {
		return "", fmt.Errorf("install step source glob must match exactly one path: %s", source)
	}
	return matches[0], nil
}

func missingKey(key string) error { return fmt.Errorf("key not found: %q", key) }

func (r *runner) targetFor(s step) (string, error) {
	if s.Target == nil {
		return "", missingKey("target")
	}
	return r.resolve(*s.Target)
}

func (r *runner) copy(s step) error {
	source, err := r.sourceFor(s)
	if err != nil {
		return err
	}
	target, err := r.targetFor(s)
	if err != nil {
		return err
	}
	if err := r.mkdirAll(filepath.Dir(target)); err != nil {
		return err
	}
	dest := destination(source, target)
	overwrite := s.Overwrite == nil || *s.Overwrite
	if pathExists(dest) && !overwrite {
		return errnoPath(syscall.EEXIST, dest)
	}
	if s.Recursive {
		return r.fuCpR(source, target, overwrite)
	}
	if overwrite && isSymlink(dest) {
		r.rmF(dest)
	}
	return r.fuCp(source, target)
}

func (r *runner) move(s step) error {
	source, err := r.sourceFor(s)
	if err != nil {
		return err
	}
	target, err := r.targetFor(s)
	if err != nil {
		return err
	}
	if err := r.mkdirAll(filepath.Dir(target)); err != nil {
		return err
	}
	dest := destination(source, target)
	if s.Overwrite != nil {
		overwrite := *s.Overwrite || s.Force
		if pathExists(dest) && !overwrite {
			return errnoPath(syscall.EEXIST, dest)
		}
		if overwrite && dest != source && (pathExists(source) || isSymlink(source)) {
			r.rmRF(dest)
		}
		if err := r.fuMv(source, target, false); err != nil {
			return err
		}
	} else if err := r.fuMv(source, target, s.Force); err != nil {
		return err
	}
	if marker, ok := r.backupMarker(dest); ok {
		if err := r.mkdirAll(filepath.Dir(marker)); err != nil {
			return err
		}
		if err := r.fuTouch(marker); err != nil {
			return err
		}
	}
	if marker, ok := r.backupMarker(source); ok {
		r.rmF(marker)
	}
	return nil
}

func (r *runner) linkDir(s step) error {
	if s.Source == nil {
		return missingKey("source")
	}
	source, err := r.resolve(*s.Source)
	if err != nil {
		return err
	}
	target, err := r.targetFor(s)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(source); err != nil {
		return errnoPath(syscall.ENOENT, source)
	}
	return filepath.WalkDir(source, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		sub, _ := filepath.Rel(source, p)
		if d.Name() == ".DS_Store" {
			return nil
		}
		dst := filepath.Join(target, sub)
		if isDir(dst) && !isSymlink(dst) {
			return nil
		}
		r.rmF(dst)
		if isSymlink(p) || regularFile(p) {
			return r.installSymlink(filepath.Dir(dst), p, filepath.Base(p))
		}
		if d.IsDir() {
			return r.mkdirAll(dst)
		}
		return nil
	})
}

func regularFile(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.Mode().IsRegular()
}

func (r *runner) linkChildren(s step) error {
	if s.Source == nil {
		return missingKey("source")
	}
	target, err := r.targetFor(s)
	if err != nil {
		return err
	}
	if err := r.mkdirAll(target); err != nil {
		return err
	}
	prefix, suffix := r.expand(s.Prefix), r.expand(s.Suffix)
	source, err := r.resolve(*s.Source)
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(source)
	if err != nil {
		return rubyErr(err, "dir_initialize", source)
	}
	for _, e := range entries {
		if err := r.installSymlink(target, filepath.Join(source, e.Name()), prefix+e.Name()+suffix); err != nil {
			return err
		}
	}
	return nil
}

func (r *runner) write(s step) error {
	if s.Content == nil {
		return errors.New("install step write requires content")
	}
	if s.Path == nil {
		return missingKey("path")
	}
	abs, err := r.resolve(*s.Path)
	if err != nil {
		return err
	}
	if s.Overwrite == nil || !*s.Overwrite {
		if pathExists(abs) {
			return nil
		}
	}
	if err := r.mkdirAll(filepath.Dir(abs)); err != nil {
		return err
	}
	return r.atomicWriteFile(abs, []byte(r.expand(*s.Content)))
}
