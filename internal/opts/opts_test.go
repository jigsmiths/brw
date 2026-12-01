package opts

import (
	"errors"
	"reflect"
	"testing"
)

type parsed struct {
	set     *Set
	prefix  *string
	dry     bool
	force   bool
	formula bool
}

func newParsed() *parsed {
	p := &parsed{set: New()}
	p.prefix = p.set.String("prefix", "/default", "prefix")
	for _, n := range []string{"dry-run", "n"} {
		p.set.BoolVar(&p.dry, n, false, "dry run")
	}
	for _, n := range []string{"force", "f"} {
		p.set.BoolVar(&p.force, n, false, "force")
	}
	for _, n := range []string{"formula", "formulae"} {
		p.set.BoolVar(&p.formula, n, false, "formulae")
	}
	return p
}

func TestParse(t *testing.T) {
	tests := []struct {
		name string
		args []string
		pos  []string
		want func(*parsed) bool
	}{
		{"positional only", []string{"a", "b"}, []string{"a", "b"}, func(p *parsed) bool { return *p.prefix == "/default" }},
		{"double dash value", []string{"--prefix", "/x", "a"}, []string{"a"}, func(p *parsed) bool { return *p.prefix == "/x" }},
		{"equals value", []string{"--prefix=/x"}, nil, func(p *parsed) bool { return *p.prefix == "/x" }},
		{"single dash long", []string{"-prefix", "/x"}, nil, func(p *parsed) bool { return *p.prefix == "/x" }},
		{"single dash long equals", []string{"-prefix=/x"}, nil, func(p *parsed) bool { return *p.prefix == "/x" }},
		{"value may start with a dash", []string{"--prefix", "-x"}, nil, func(p *parsed) bool { return *p.prefix == "-x" }},
		{"cluster", []string{"-qvd"}, nil, func(p *parsed) bool {
			return p.set.Universal == Universal{Quiet: true, Verbose: true, Debug: true}
		}},
		{"cluster with a brw short", []string{"-fnq"}, nil, func(p *parsed) bool { return p.force && p.dry && p.set.Universal.Quiet }},
		{"options after positionals", []string{"a", "-f", "b"}, []string{"a", "b"}, func(p *parsed) bool { return p.force }},
		{"terminator", []string{"-f", "--", "-n", "--force"}, []string{"-n", "--force"}, func(p *parsed) bool { return p.force && !p.dry }},
		{"lone dash is positional", []string{"-"}, []string{"-"}, func(*parsed) bool { return true }},
		{"unique prefix", []string{"--dry"}, nil, func(p *parsed) bool { return p.dry }},
		{"aliases are not ambiguous", []string{"--form"}, nil, func(p *parsed) bool { return p.formula }},
		{"exact name beats prefix", []string{"--force"}, nil, func(p *parsed) bool { return p.force }},
		{"universal long", []string{"--quiet", "--verbose", "--debug"}, nil, func(p *parsed) bool {
			return p.set.Universal == Universal{Quiet: true, Verbose: true, Debug: true}
		}},
	}
	for _, tt := range tests {
		p := newParsed()
		pos, err := p.set.Parse(tt.args)
		if err != nil || !reflect.DeepEqual(pos, tt.pos) || !tt.want(p) {
			t.Errorf("%s: Parse(%q) = %q, %v (state %+v)", tt.name, tt.args, pos, err, p.set.Universal)
		}
	}
}

func TestParseErrors(t *testing.T) {
	tests := []struct {
		args []string
		want string
	}{
		{[]string{"--bogus"}, "invalid option: --bogus"},
		{[]string{"-x"}, "invalid option: -x"},
		{[]string{"-qx"}, "invalid option: -x"},
		{[]string{"--prefix"}, "missing argument: --prefix"},
		{[]string{"-prefix"}, "missing argument: -prefix"},
		{[]string{"--quiet=1"}, "needless argument: --quiet=1"},
		{[]string{"--z"}, "invalid option: --z"},
		{[]string{"--fo"}, "ambiguous option: --fo"},
	}
	for _, tt := range tests {
		if _, err := newParsed().set.Parse(tt.args); err == nil || err.Error() != tt.want {
			t.Errorf("Parse(%q) error = %v, want %q", tt.args, err, tt.want)
		}
	}
}

func TestHelpStopsParsing(t *testing.T) {
	for _, arg := range []string{"-h", "--help", "-qh"} {
		if _, err := newParsed().set.Parse([]string{arg, "--bogus"}); !errors.Is(err, ErrHelp) {
			t.Errorf("Parse(%q) error = %v, want ErrHelp", arg, err)
		}
	}
}

func TestOptionalValue(t *testing.T) {
	tests := []struct {
		name  string
		args  []string
		value string
		seen  bool
		pos   []string
	}{
		{"absent", []string{"a"}, "", false, []string{"a"}},
		{"bare", []string{"--json"}, "bare", true, nil},
		{"equals", []string{"--json=v2"}, "v2", true, nil},
		{"single dash", []string{"-json=v2"}, "v2", true, nil},
		{"empty value", []string{"--json="}, "", true, nil},
		{"never takes the next argument", []string{"--json", "v2"}, "bare", true, []string{"v2"}},
		{"last wins", []string{"--json=v1", "--json=v2"}, "v2", true, nil},
		{"unique prefix", []string{"--js"}, "bare", true, nil},
	}
	for _, tt := range tests {
		p := newParsed()
		var value string
		p.set.OptionalStringVar(&value, "json", "bare", "json")
		pos, err := p.set.Parse(tt.args)
		var seen bool
		p.set.Visit(func(name string) { seen = seen || name == "json" })
		if err != nil || value != tt.value || seen != tt.seen || !reflect.DeepEqual(pos, tt.pos) {
			t.Errorf("%s: Parse(%q) = %q, %v, value %q, seen %v", tt.name, tt.args, pos, err, value, seen)
		}
	}
}

func TestVisitReportsPassedOptionsInOrder(t *testing.T) {
	p := newParsed()
	if _, err := p.set.Parse([]string{"-n", "--prefix=/x", "--force"}); err != nil {
		t.Fatal(err)
	}
	var got []string
	p.set.Visit(func(name string) { got = append(got, name) })
	if want := []string{"n", "prefix", "force"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Visit = %q, want %q", got, want)
	}
}
