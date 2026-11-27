package rubyre

import (
	"strings"
	"unicode/utf8"
)

// RuntimeError is a Ruby exception raised while substituting, such as IndexError.
type RuntimeError struct {
	Class string
	Msg   string
}

func (e *RuntimeError) Error() string { return e.Class + ": " + e.Msg }

type finder func(from int) ([]Span, error)

type groupLookup struct {
	numeric bool
	byName  func(name string, spans []Span) (int, bool)
}

// Replace is String#gsub (global) or String#sub with a replacement string; changed reports whether anything matched.
func (re *Regexp) Replace(text, repl string, global bool) (out string, changed bool, err error) {
	if !utf8.ValidString(text) {
		return "", false, ErrInvalidUTF8
	}
	find := func(from int) ([]Span, error) {
		m, err := re.find(text, from)
		if m == nil || err != nil {
			return nil, err
		}
		return m.Spans, nil
	}
	lookup := groupLookup{
		numeric: len(re.prog.groupNames) == 0,
		byName: func(name string, spans []Span) (int, bool) {
			return re.groupForName(name, &Match{spans})
		},
	}
	return substitute(text, repl, global, find, lookup)
}

// ReplaceString is String#gsub or String#sub with a string pattern, which Ruby matches literally.
func ReplaceString(text, pattern, repl string, global bool) (string, bool, error) {
	find := func(from int) ([]Span, error) {
		if from > len(text) {
			return nil, nil
		}
		i := strings.Index(text[from:], pattern)
		if i < 0 {
			return nil, nil
		}
		return []Span{{from + i, from + i + len(pattern), true}}, nil
	}
	lookup := groupLookup{byName: func(string, []Span) (int, bool) { return 0, false }}
	return substitute(text, repl, global, find, lookup)
}

func substitute(text, repl string, global bool, find finder, lookup groupLookup) (string, bool, error) {
	var b strings.Builder
	last, from := 0, 0
	changed := false
	for {
		spans, err := find(from)
		if err != nil {
			return "", false, err
		}
		if spans == nil {
			break
		}
		changed = true
		whole := spans[0]
		b.WriteString(text[last:whole.Start])
		if err := expandReplacement(&b, repl, text, spans, lookup); err != nil {
			return "", false, err
		}
		last = whole.End
		from = whole.End
		if whole.End == whole.Start {
			if whole.End >= len(text) {
				break
			}
			_, w := decodeRune(text[whole.End:])
			b.WriteString(text[whole.End : whole.End+w])
			last = whole.End + w
			from = last
		}
		if !global {
			break
		}
	}
	if !changed {
		return text, false, nil
	}
	b.WriteString(text[last:])
	return b.String(), true, nil
}

// expandReplacement follows rb_reg_regsub.
func expandReplacement(b *strings.Builder, repl, text string, spans []Span, lookup groupLookup) error {
	writeGroup := func(n int) {
		if n >= len(spans) || !spans[n].Matched {
			return
		}
		b.WriteString(text[spans[n].Start:spans[n].End])
	}
	for i := 0; i < len(repl); i++ {
		c := repl[i]
		if c != '\\' || i+1 == len(repl) {
			b.WriteByte(c)
			continue
		}
		i++
		e := repl[i]
		switch {
		case e >= '1' && e <= '9':
			if lookup.numeric {
				writeGroup(int(e - '0'))
			}
		case e == 'k':
			if i+1 < len(repl) && repl[i+1] == '<' {
				end := strings.IndexByte(repl[i+2:], '>')
				if end < 0 {
					return &RuntimeError{"RuntimeError", "invalid group name reference format"}
				}
				name := repl[i+2 : i+2+end]
				n, ok := lookup.byName(name, spans)
				if !ok || n < 1 {
					return &RuntimeError{"IndexError", "undefined group name reference: " + name}
				}
				writeGroup(n)
				i += 2 + end
				continue
			}
			b.WriteString(`\k`)
		case e == '0' || e == '&':
			writeGroup(0)
		case e == '`':
			b.WriteString(text[:spans[0].Start])
		case e == '\'':
			b.WriteString(text[spans[0].End:])
		case e == '\\':
			b.WriteByte('\\')
		default:
			b.WriteByte('\\')
			b.WriteByte(e)
		}
	}
	return nil
}
