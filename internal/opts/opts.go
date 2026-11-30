// Package opts parses command-line options the way brew does, plus brw's single-dash long forms.
package opts

import (
	"errors"
	"fmt"
	"strings"
)

// ErrHelp is returned as soon as -h or --help is seen.
var ErrHelp = errors.New("flag: help requested")

// Universal holds the switches every brew command accepts.
type Universal struct {
	Quiet, Verbose, Debug bool
}

type kind int

const (
	kindSwitch kind = iota
	kindValue
)

type option struct {
	name   string
	usage  string
	kind   kind
	target any
	set    func(value string)
}

// Set is the options of one command.
type Set struct {
	Universal Universal
	options   []*option
	seen      []string
}

// New returns a Set with the universal options registered.
func New() *Set {
	s := &Set{}
	for _, n := range []string{"quiet", "q"} {
		s.BoolVar(&s.Universal.Quiet, n, false, "make some output more quiet")
	}
	for _, n := range []string{"verbose", "v"} {
		s.BoolVar(&s.Universal.Verbose, n, false, "make some output more verbose")
	}
	for _, n := range []string{"debug", "d"} {
		s.BoolVar(&s.Universal.Debug, n, false, "display any debugging information")
	}
	var help bool
	for _, n := range []string{"help", "h"} {
		s.BoolVar(&help, n, false, "show this message")
	}
	return s
}

// BoolVar registers a switch; names that share a pointer are aliases of one option.
func (s *Set) BoolVar(p *bool, name string, value bool, usage string) {
	*p = value
	s.add(&option{name: name, usage: usage, kind: kindSwitch, target: p, set: func(string) { *p = true }})
}

func (s *Set) Bool(name string, value bool, usage string) *bool {
	p := new(bool)
	s.BoolVar(p, name, value, usage)
	return p
}

// StringVar registers an option that takes a value.
func (s *Set) StringVar(p *string, name, value, usage string) {
	*p = value
	s.add(&option{name: name, usage: usage, kind: kindValue, target: p, set: func(v string) { *p = v }})
}

func (s *Set) String(name, value, usage string) *string {
	p := new(string)
	s.StringVar(p, name, value, usage)
	return p
}

func (s *Set) add(o *option) {
	s.options = append(s.options, o)
}

// Visit calls fn with the registered name of each option that was passed, in order.
func (s *Set) Visit(fn func(name string)) {
	for _, n := range s.seen {
		fn(n)
	}
}

func (s *Set) exact(name string) *option {
	for _, o := range s.options {
		if o.name == name {
			return o
		}
	}
	return nil
}

// long finds a double-dash option by exact name or by a prefix that only one option has, as Ruby's OptionParser does.
func (s *Set) long(name string) (*option, error) {
	if o := s.exact(name); o != nil {
		return o, nil
	}
	var found *option
	for _, o := range s.options {
		if len(o.name) < 2 || !strings.HasPrefix(o.name, name) {
			continue
		}
		if found != nil && found.target != o.target {
			return nil, fmt.Errorf("ambiguous option: --%s", name)
		}
		if found == nil {
			found = o
		}
	}
	if found == nil {
		return nil, fmt.Errorf("invalid option: --%s", name)
	}
	return found, nil
}

func (s *Set) apply(o *option, value string) error {
	s.seen = append(s.seen, o.name)
	switch o.name {
	case "help", "h":
		return ErrHelp
	}
	o.set(value)
	return nil
}

// Parse returns the positional arguments. Options may follow them, and nothing after "--" is an option.
func (s *Set) Parse(args []string) ([]string, error) {
	var pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			return append(pos, args[i+1:]...), nil
		case a == "-" || !strings.HasPrefix(a, "-"):
			pos = append(pos, a)
		case strings.HasPrefix(a, "--"):
			name, value, hasValue := strings.Cut(a[2:], "=")
			o, err := s.long(name)
			if err != nil {
				return nil, err
			}
			if i, err = s.take(o, a, value, hasValue, args, i); err != nil {
				return nil, err
			}
		default:
			name, value, hasValue := strings.Cut(a[1:], "=")
			if o := s.exact(name); o != nil {
				var err error
				if i, err = s.take(o, a, value, hasValue, args, i); err != nil {
					return nil, err
				}
				continue
			}
			var err error
			if i, err = s.cluster(a, args, i); err != nil {
				return nil, err
			}
		}
	}
	return pos, nil
}

// take applies o, reading its value from the "=" part or the next argument, and returns the index of the last argument used.
func (s *Set) take(o *option, token, value string, hasValue bool, args []string, i int) (int, error) {
	switch {
	case o.kind == kindSwitch && hasValue:
		return i, fmt.Errorf("needless argument: %s", token)
	case o.kind == kindValue && !hasValue:
		if i+1 >= len(args) {
			return i, fmt.Errorf("missing argument: %s", token)
		}
		i++
		value = args[i]
	}
	return i, s.apply(o, value)
}

// cluster handles -qv: single-letter options in one argument, the last of which may take the rest as its value.
func (s *Set) cluster(token string, args []string, i int) (int, error) {
	letters := token[1:]
	for j := 0; j < len(letters); j++ {
		o := s.exact(letters[j : j+1])
		if o == nil {
			return i, fmt.Errorf("invalid option: -%s", letters[j:j+1])
		}
		if o.kind == kindSwitch {
			if err := s.apply(o, ""); err != nil {
				return i, err
			}
			continue
		}
		if rest := strings.TrimPrefix(letters[j+1:], "="); rest != "" {
			return i, s.apply(o, rest)
		}
		var err error
		i, err = s.take(o, "-"+letters[j:j+1], "", false, args, i)
		return i, err
	}
	return i, nil
}
