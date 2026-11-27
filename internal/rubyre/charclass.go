package rubyre

import (
	"strings"
	"unicode"
)

const asciiLimit = 0x80

// rangeMode is the (?a) (?u) (?d) switch: which characters \w, \d, \s, \b and POSIX brackets cover.
type rangeMode int

const (
	rangeDefault rangeMode = iota
	rangeASCII
	rangeUnicode
)

type classItem struct {
	lo, hi rune
	pred   func(rune) bool
	sub    *charClass
	ascii  bool
}

// charClass is a bracket expression or a single-character escape such as \d.
type charClass struct {
	neg   bool
	fold  bool
	items []classItem
	and   *charClass
	ascii [2]uint64
	built bool
}

func (c *charClass) addRange(lo, hi rune) { c.items = append(c.items, classItem{lo: lo, hi: hi}) }
func (c *charClass) addPred(f func(rune) bool) {
	c.items = append(c.items, classItem{lo: 1, hi: 0, pred: f})
}

// addASCIIPred adds an ASCII-range type such as \w, whose members do not pull in non-ASCII case variants.
func (c *charClass) addASCIIPred(f func(rune) bool) {
	c.items = append(c.items, classItem{lo: 1, hi: 0, pred: f, ascii: true})
}
func (c *charClass) addSub(s *charClass) { c.items = append(c.items, classItem{lo: 1, hi: 0, sub: s}) }

// predSkip says which type-based members (\w, [[:alpha:]], \p{..}) membership tests ignore.
type predSkip int

const (
	skipNone predSkip = iota
	skipASCIITypes
	skipAllTypes
)

func (c *charClass) itemsMatch(r rune, skip predSkip) bool {
	for i := range c.items {
		it := &c.items[i]
		switch {
		case it.pred != nil:
			if skip == skipAllTypes || skip == skipASCIITypes && it.ascii {
				continue
			}
			if it.pred(r) {
				return true
			}
		case it.sub != nil:
			if it.sub.member(r, skip) {
				return true
			}
		case r >= it.lo && r <= it.hi:
			return true
		}
	}
	return false
}

// base is membership before case folding and the final negation; nested classes are already materialized.
func (c *charClass) base(r rune, skip predSkip) bool {
	in := c.itemsMatch(r, skip)
	if in && c.and != nil {
		in = c.and.member(r, skip)
	}
	return in
}

// member is membership in a nested class, negation included.
func (c *charClass) member(r rune, skip predSkip) bool {
	if c.neg {
		skip = skipNone
	}
	return c.base(r, skip) != c.neg
}

// explicit is membership through listed characters and ranges only.
func (c *charClass) explicit(r rune) bool { return c.base(r, skipAllTypes) && !c.neg }

// matches folds case once, on the outermost class, as Onigmo does. A non-ASCII character does not match
// through an ASCII-range type, so \w does not match the Kelvin sign under /i although k is a word character.
func (c *charClass) matches(r rune) bool {
	in := c.base(r, skipNone)
	if !in && c.fold {
		for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
			if c.base(f, skipNone) && (r < asciiLimit || f >= asciiLimit || c.base(f, skipASCIITypes)) {
				in = true
				break
			}
		}
	}
	return in != c.neg
}

func (c *charClass) has(r rune) bool {
	if r < asciiLimit {
		return c.ascii[r>>6]&(1<<(uint(r)&63)) != 0
	}
	return c.matches(r)
}

func (c *charClass) build() {
	if c.built {
		return
	}
	c.built = true
	for r := range rune(asciiLimit) {
		if c.matches(r) {
			c.ascii[r>>6] |= 1 << (uint(r) & 63)
		}
	}
}

func inRanges(rs []rune) func(rune) bool {
	return func(r rune) bool {
		lo, hi := 0, len(rs)/2
		for lo < hi {
			mid := (lo + hi) / 2
			switch {
			case r < rs[mid*2]:
				hi = mid
			case r > rs[mid*2+1]:
				lo = mid + 1
			default:
				return true
			}
		}
		return false
	}
}

func isASCIIWord(r rune) bool {
	return r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
}
func isASCIIDigit(r rune) bool { return r >= '0' && r <= '9' }
func isASCIISpace(r rune) bool { return r == ' ' || r >= '\t' && r <= '\r' }
func isHexDigit(r rune) bool {
	return r >= '0' && r <= '9' || r >= 'a' && r <= 'f' || r >= 'A' && r <= 'F'
}

var (
	unicodeWord  = inRanges(generatedPosix["word"])
	unicodeDigit = inRanges(generatedPosix["digit"])
	unicodeSpace = inRanges(generatedPosix["space"])
)

type ctypeKind int

const (
	ctWord ctypeKind = iota
	ctDigit
	ctSpace
)

func ctypeFunc(k ctypeKind, m rangeMode) func(rune) bool {
	if m == rangeUnicode {
		return [...]func(rune) bool{unicodeWord, unicodeDigit, unicodeSpace}[k]
	}
	return [...]func(rune) bool{isASCIIWord, isASCIIDigit, isASCIISpace}[k]
}

// wordBoundaryFunc is the word predicate \b uses; only (?a) narrows it to ASCII.
func wordBoundaryFunc(m rangeMode) func(rune) bool {
	if m == rangeASCII {
		return isASCIIWord
	}
	return unicodeWord
}

func posixFunc(name string, m rangeMode) (func(rune) bool, bool) {
	rs, ok := generatedPosix[name]
	if !ok {
		return nil, false
	}
	f := inRanges(rs)
	if m == rangeASCII {
		return func(r rune) bool { return r < asciiLimit && f(r) }, true
	}
	return f, true
}

func normalizeName(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if r != ' ' && r != '_' && r != '-' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// propertyRanges returns the code points of a \p{...} name, ignoring case, spaces, hyphens and underscores.
func propertyRanges(name string) ([]rune, bool) {
	i, ok := propertyNames[normalizeName(name)]
	if !ok {
		return nil, false
	}
	return propertySets[i], true
}

// propertyFunc resolves the name inside \p{...}, which is Unicode whatever the (?a) option says.
func propertyFunc(name string) (func(rune) bool, bool) {
	if f, ok := posixFunc(normalizeName(name), rangeUnicode); ok {
		return f, true
	}
	rs, ok := propertyRanges(name)
	if !ok {
		return nil, false
	}
	return inRanges(rs), true
}
