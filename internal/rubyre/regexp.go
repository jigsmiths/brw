// Package rubyre is a backtracking regular expression engine with Ruby (Onigmo) semantics.
//
// Unlike Ruby, a match that needs more than the step budget fails with ErrStepLimit instead of running on,
// and Onigmo search-optimizer quirks around multi-character case folds are not copied.
package rubyre

import (
	"errors"
	"slices"
	"strings"
	"unicode/utf8"
)

type Regexp struct {
	src  string
	prog *program
	opts Options
}

type Span struct {
	Start, End int
	Matched    bool
}

// Match holds the whole match at index 0, then each group.
type Match struct {
	Spans []Span
}

var errInvalidUTF8 = errors.New("ArgumentError: invalid byte sequence in UTF-8")

// ErrInvalidUTF8 is returned when a regexp is matched against text that is not valid UTF-8, as Ruby does.
var ErrInvalidUTF8 = errInvalidUTF8

func (re *Regexp) String() string { return re.src }

func (re *Regexp) NumGroups() int { return re.prog.numGroups }

func (re *Regexp) GroupNames() []string { return re.prog.nameOrder }

// groupForName is the group number Ruby picks for a name given a match: the last one that matched.
func (re *Regexp) groupForName(name string, m *Match) (int, bool) {
	ids, ok := re.prog.groupNames[name]
	if !ok {
		return 0, false
	}
	for _, id := range slices.Backward(ids) {
		if m.Spans[id].Matched {
			return id, true
		}
	}
	return ids[len(ids)-1], true
}

func (re *Regexp) Find(text string, from int) (*Match, error) {
	if !utf8.ValidString(text) {
		return nil, errInvalidUTF8
	}
	return re.find(text, from)
}

// find is Find for text already known to be valid UTF-8.
func (re *Regexp) find(text string, from int) (*Match, error) {
	if from > len(text) {
		return nil, nil
	}
	prog := re.prog
	if prog.required != "" && !strings.Contains(text[from:], prog.required) {
		return nil, nil
	}
	m := newVM(prog, text, from)
	for s := from; s <= len(text); {
		if prog.anchoredBOT && s > 0 {
			return nil, nil
		}
		if prog.useFirst {
			for s < len(text) && !prog.first[text[s]] {
				s++
			}
			if s >= len(text) {
				return nil, nil
			}
		}
		if prog.prefix != "" {
			i := strings.Index(text[s:], prog.prefix)
			if i < 0 {
				return nil, nil
			}
			s += i
		}
		m.regs[0] = s
		end, ok, err := m.run(0, s)
		if err != nil {
			return nil, err
		}
		if ok {
			spans := make([]Span, len(m.caps))
			for i, c := range m.caps {
				spans[i] = Span{c.s, c.e, c.ok}
			}
			spans[0] = Span{m.regs[0], end, true}
			return &Match{spans}, nil
		}
		if s >= len(text) {
			break
		}
		if text[s] < utf8RuneSelf {
			s++
		} else {
			_, w := decodeRune(text[s:])
			s += w
		}
	}
	return nil, nil
}
