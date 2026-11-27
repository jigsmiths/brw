package rubyre

import (
	"slices"
)

type behindAlt struct {
	n      node
	length int
}

const (
	lenTopAlt  = -2
	maxCallLen = 16
)

func unwrapGroups(n node) node {
	for {
		nc, ok := n.(*ncGroup)
		if !ok {
			return n
		}
		n = nc.body
	}
}

func lookbehindAnchorAllowed(k assertKind) bool {
	return k != assertEOT && k != assertEOTNL
}

// charLength follows Onigmo's get_char_length_tree: the fixed length of n in characters, lenTopAlt for a
// top-level alternation of different lengths, or false when n is not allowed in a look-behind.
func (c *compiler) charLength(n node, level int) (int, bool) {
	level++
	switch x := n.(type) {
	case emptyNode, keepNode:
		return 0, true
	case *litNode:
		if x.fold {
			// Ruby counts a case-insensitive literal by its full case folding, so "ß" spans two characters.
			return len(foldString(x.runes)), true
		}
		return len(x.runes), true
	case *anyNode:
		return 1, true
	case *setNode:
		return 1, true
	case *assertNode:
		return 0, lookbehindAnchorAllowed(x.kind)
	case *lookNode:
		return 0, x.behind
	case *ncGroup:
		return c.charLength(x.body, level-1)
	case *groupNode:
		if c.lbNeg && x.id > 0 {
			return 0, false
		}
		return c.charLength(x.body, level)
	case *callNode:
		if c.callDepth >= maxCallLen {
			return 0, false
		}
		c.callDepth++
		defer func() { c.callDepth-- }()
		body := c.root
		if x.num != 0 {
			body = c.groupByID[x.num].body
		}
		return c.charLength(body, level)
	case catNode:
		sum := 0
		for _, it := range x {
			l, ok := c.charLength(it, level)
			if !ok || l < 0 {
				return 0, false
			}
			sum += l
		}
		return sum, true
	case altNode:
		same, length := true, 0
		for i, it := range x {
			l, ok := c.charLength(it, level)
			if !ok {
				return 0, false
			}
			if l < 0 {
				same = false
			} else if i == 0 {
				length = l
			} else if l != length {
				same = false
			}
		}
		if !same {
			if level == 1 {
				return lenTopAlt, true
			}
			return 0, false
		}
		return length, true
	case *repeatNode:
		if x.infinite || x.min != x.max {
			return 0, false
		}
		l, ok := c.charLength(x.body, level)
		if !ok || l < 0 {
			return 0, false
		}
		return l * x.min, true
	}
	return 0, false
}

func (c *compiler) behindAlternatives(x *lookNode) ([]behindAlt, bool) {
	c.lbNeg = x.negat
	defer func() { c.lbNeg = false }()
	body := unwrapGroups(x.body)
	l, ok := c.charLength(body, 0)
	if !ok {
		return nil, false
	}
	if l >= 0 {
		return []behindAlt{{body, l}}, true
	}
	alt, ok := body.(altNode)
	if !ok {
		return nil, false
	}
	var out []behindAlt
	for _, a := range alt {
		a = unwrapGroups(a)
		al, ok := c.charLength(a, 1)
		if !ok || al < 0 {
			return nil, false
		}
		out = append(out, behindAlt{a, al})
	}
	return out, true
}

// multiFoldAlts lists the folded strings a case-insensitive class also matches, such as "ss" for [ß].
func (c *compiler) multiFoldAlts(cc *charClass) [][]rune {
	if !cc.fold || cc.neg {
		return nil
	}
	keys := make([]rune, 0, len(multiFold))
	for k := range multiFold {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var out [][]rune
	seen := map[string]bool{}
	for _, k := range keys {
		if !cc.explicit(k) {
			continue
		}
		f := foldRune(k)
		if s := string(f); !seen[s] {
			seen[s] = true
			out = append(out, f)
		}
	}
	return out
}
