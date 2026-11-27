package rubyre

import "unicode"

// byteSet is a set of possible first bytes of a match.
type byteSet [256]bool

func (s *byteSet) markHigh() {
	for b := asciiLimit; b < len(s); b++ {
		s[b] = true
	}
}

func (s *byteSet) markRune(r rune) {
	if r < asciiLimit {
		s[r] = true
		return
	}
	s.markHigh()
}

// markOrbit marks r and every rune that folds together with it.
func (s *byteSet) markOrbit(r rune) {
	s.markRune(r)
	for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
		s.markRune(f)
	}
}

// requiredLiteral is the longest case-sensitive literal that every match consumes, or "".
func requiredLiteral(n node) string {
	switch x := n.(type) {
	case *litNode:
		if !x.fold {
			return string(x.runes)
		}
	case catNode:
		best := ""
		for _, it := range x {
			if s := requiredLiteral(it); len(s) > len(best) {
				best = s
			}
		}
		return best
	case *groupNode:
		return requiredLiteral(x.body)
	case *ncGroup:
		return requiredLiteral(x.body)
	case *atomicNode:
		return requiredLiteral(x.body)
	case *repeatNode:
		if x.min >= 1 {
			return requiredLiteral(x.body)
		}
	}
	return ""
}

// firstSet adds the bytes a match of n can start with. nullable reports that n can match without
// consuming; ok is false when the set cannot be known.
func (c *compiler) firstSet(n node, set *byteSet) (nullable, ok bool) {
	switch x := n.(type) {
	case emptyNode, keepNode, *assertNode, *lookNode:
		return true, true
	case *litNode:
		if len(x.runes) == 0 {
			return true, true
		}
		r := x.runes[0]
		if !x.fold || !hasFold(r) {
			set.markRune(r)
			return false, true
		}
		set.markHigh()
		set.markOrbit(foldRune(r)[0])
		set.markOrbit(r)
		return false, true
	case *anyNode:
		for b := range set {
			if x.nl || b != '\n' {
				set[b] = true
			}
		}
		return false, true
	case *setNode:
		for b := range rune(asciiLimit) {
			if x.cc.has(b) {
				set[b] = true
			}
		}
		set.markHigh()
		for _, alt := range c.multiFoldAlts(x.cc) {
			set.markOrbit(alt[0])
		}
		return false, true
	case graphemeNode:
		for b := range set {
			set[b] = true
		}
		return false, true
	case *ncGroup:
		return c.firstSet(x.body, set)
	case *groupNode:
		return c.firstSet(x.body, set)
	case *atomicNode:
		return c.firstSet(x.body, set)
	case catNode:
		for _, it := range x {
			nl, ok := c.firstSet(it, set)
			if !ok {
				return false, false
			}
			if !nl {
				return false, true
			}
		}
		return true, true
	case altNode:
		any := false
		for _, it := range x {
			nl, ok := c.firstSet(it, set)
			if !ok {
				return false, false
			}
			any = any || nl
		}
		return any, true
	case *repeatNode:
		nl, ok := c.firstSet(x.body, set)
		return nl || x.min == 0, ok
	}
	return false, false
}
