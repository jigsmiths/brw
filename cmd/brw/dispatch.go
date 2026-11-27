package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jigsmiths/brw/internal/opts"
	"github.com/jigsmiths/brw/internal/relocate"
	"github.com/jigsmiths/brw/internal/ui"
)

const (
	helpColumn       = 35
	helpWidth        = 80
	helpOptionIndent = "  "
)

type optionSpec struct {
	names []string // the first is the one conflicts and lookups use
	value bool
	desc  string
}

// commandSpec mirrors what brew's argument parser knows about a command.
type commandSpec struct {
	usage     string
	desc      string
	options   []optionSpec
	conflicts [][2]string
	named     namedArgs
}

type namedArgs int

const (
	namedAny namedArgs = iota
	namedNone
)

var commonOptions = []optionSpec{
	{names: []string{"-d", "--debug"}, desc: "Display any debugging information."},
	{names: []string{"-q", "--quiet"}, desc: "Make some output more quiet."},
	{names: []string{"-v", "--verbose"}, desc: "Make some output more verbose."},
	{names: []string{"-h", "--help"}, desc: "Show this message."},
}

func (c commandSpec) help() string {
	var b strings.Builder
	b.WriteString("Usage: " + c.usage + "\n\n" + c.desc + "\n\n")
	for _, o := range slices.Concat(c.options, commonOptions) {
		b.WriteString(o.helpLines())
	}
	return strings.TrimSuffix(b.String(), "\n")
}

func (o optionSpec) helpLines() string {
	var short, long []string
	for _, n := range o.names {
		if strings.HasPrefix(n, "--") {
			long = append(long, n)
		} else {
			short = append(short, n)
		}
	}
	left := helpOptionIndent + "    " + strings.Join(long, ", ")
	if len(short) > 0 {
		left = helpOptionIndent + strings.Join(short, ", ") + ", " + strings.Join(long, ", ")
	}
	left += strings.Repeat(" ", max(helpColumn-len(left), 1))
	indent := strings.Repeat(" ", helpColumn)
	var out strings.Builder
	line := left
	empty := true
	for w := range strings.FieldsSeq(o.desc) {
		switch {
		case empty:
			line += w
		case len(line)+1+len(w) > helpWidth:
			out.WriteString(line + "\n")
			line = indent + w
		default:
			line += " " + w
		}
		empty = false
	}
	out.WriteString(line + "\n")
	// brew wraps the markdown source, so the backticks count toward the width but are not shown.
	return strings.ReplaceAll(out.String(), "`", "")
}

type parsedArgs struct {
	set   map[string]bool
	value map[string]string
	named []string

	universal opts.Universal
}

// invalidOption is brew's OptionParser failure, which prints the command's help first.
type invalidOption struct {
	spec commandSpec
	name string
}

func (e invalidOption) Error() string { return "invalid option: " + e.name }
func (e invalidOption) report(w io.Writer) {
	_, _ = io.WriteString(w, e.spec.help()+"\n")
	ui.Error(w, e)
}

// invalidUsage is brew's UsageError.
type invalidUsage struct {
	spec commandSpec
	msg  string
}

func (e invalidUsage) Error() string { return "Invalid usage: " + e.msg }
func (e invalidUsage) report(w io.Writer) {
	_, _ = io.WriteString(w, e.spec.help()+"\n\n")
	ui.Error(w, e)
}

func helpRequested(args []string) bool {
	for _, a := range args {
		if a == "--" {
			return false
		}
		if a == "-h" || a == "--help" || a == "--usage" || a == "-?" {
			return true
		}
	}
	return false
}

func (c commandSpec) parse(args []string) (parsedArgs, error) {
	p := parsedArgs{set: map[string]bool{}, value: map[string]string{}}
	fs := opts.New()
	keyOf := map[string]string{}
	values := map[string]*string{}
	for _, o := range c.options {
		key := o.names[0]
		var value string
		if o.value {
			values[key] = &value
		}
		for _, n := range o.names {
			name := strings.TrimLeft(n, "-")
			keyOf[name] = key
			if o.value {
				fs.StringVar(&value, name, "", o.desc)
			} else {
				fs.BoolVar(new(bool), name, false, o.desc)
			}
		}
	}
	named, err := fs.Parse(args)
	if err != nil {
		if name, ok := strings.CutPrefix(err.Error(), "invalid option: "); ok {
			return p, invalidOption{c, name}
		}
		return p, brewError(err.Error())
	}
	p.named = named
	p.universal = fs.Universal
	fs.Visit(func(name string) {
		if key, ok := keyOf[name]; ok {
			p.set[key] = true
			if v, ok := values[key]; ok {
				p.value[key] = *v
			}
		}
	})
	for _, pair := range c.conflicts {
		if p.set[pair[0]] && p.set[pair[1]] {
			return p, invalidUsage{c, "Options " + pair[0] + " and " + pair[1] + " are mutually exclusive."}
		}
	}
	if c.named == namedNone && len(p.named) > 0 {
		return p, invalidUsage{c, "This command does not take named arguments."}
	}
	return p, nil
}

// start parses args, or prints the help when it was asked for.
func (c commandSpec) start(e *env, args []string) (p parsedArgs, done bool, err error) {
	if helpRequested(args) {
		_, err = fmt.Fprintln(e.out, c.help())
		return p, true, err
	}
	p, err = c.parse(args)
	e.quiet, e.verbose, e.debug = p.universal.Quiet, p.universal.Verbose, p.universal.Debug
	return p, false, err
}

var dispatchers = map[string]func(*env, []string) error{
	"--prefix":     prefixCommand,
	"--cellar":     cellarCommand,
	"--caskroom":   caskroomCommand,
	"--cache":      cacheCommand,
	"--repository": repositoryCommand,
	"--taps":       tapsCommand,
	"--version":    versionFlagCommand,
	"--env":        envCommand,
	"config":       configCommand,
	"shellenv":     shellenvCommand,
}

type locations struct {
	prefix, cellar, repository, library, caskroom, cache string
}

// locations honours HOMEBREW_PREFIX like brew's own scripts, then the host default; unlike the
// other commands it ignores -prefix, which a bare flag such as --prefix cannot carry.
func (e *env) locations() locations {
	prefix := os.Getenv("HOMEBREW_PREFIX")
	if prefix == "" {
		prefix = e.hostPrefix()
	}
	loc := relocate.ForPrefix(prefix)
	cellar := loc.Cellar
	if repoCellar := filepath.Join(loc.Repository, "Cellar"); isDir(repoCellar) {
		cellar = repoCellar
	}
	if def := filepath.Join(e.hostPrefix(), "Cellar"); def != cellar {
		if real, err := filepath.EvalSymlinks(def); err == nil && real == cellar {
			cellar = def
		}
	}
	return locations{prefix: prefix, cellar: cellar, repository: loc.Repository, library: loc.Library,
		caskroom: filepath.Join(prefix, "Caskroom"), cache: brewCache()}
}

func isDir(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.IsDir()
}

func (e *env) println(lines ...string) error {
	for _, l := range lines {
		if _, err := fmt.Fprintln(e.out, l); err != nil {
			return err
		}
	}
	return nil
}
