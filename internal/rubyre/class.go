package rubyre

import "strings"

var posixNames = map[string]bool{
	"alnum": true, "alpha": true, "ascii": true, "blank": true, "cntrl": true, "digit": true, "graph": true,
	"lower": true, "print": true, "punct": true, "space": true, "upper": true, "xdigit": true, "word": true,
}

// parseClass reads a bracket expression after its opening bracket.
func (p *parser) parseClass(top bool) *charClass {
	cc := &charClass{fold: top && p.f.icase}
	if p.peek() == '^' {
		cc.neg = true
		p.pos++
	}
	p.parseClassItems(cc, true)
	if !p.more() {
		p.fail("premature end of char-class")
	}
	p.pos++ // ]
	cc.build()
	return cc
}

func (p *parser) closingBracketFollows() bool {
	for i := p.pos + 1; i < len(p.src); i++ {
		switch p.src[i] {
		case '\\':
			i++
		case ']':
			return true
		}
	}
	return false
}

// parseClassItems fills cc up to, but not including, the closing bracket.
func (p *parser) parseClassItems(cc *charClass, first bool) {
	for {
		if !p.more() {
			return
		}
		c := p.peek()
		if c == ']' {
			if !first {
				return
			}
			if !p.closingBracketFollows() {
				p.fail("empty char-class")
			}
			first = false
			p.pos++
			p.classChar(cc, ']')
			continue
		}
		first = false
		switch {
		case c == '[':
			if p.posixBracket(cc) {
				p.rejectRangeAfterValue()
				continue
			}
			p.pos++
			sub := p.parseClass(false)
			cc.addSub(sub)
			p.rejectRangeAfterValue()
		case c == '&' && p.peekAt(1) == '&':
			p.pos += 2
			rest := &charClass{}
			p.parseClassItems(rest, false)
			if cc.and != nil {
				rest.and = cc.and
			}
			cc.and = rest
			return
		case c == '\\':
			p.pos++
			if !p.more() {
				p.fail("too short escape sequence")
			}
			e := p.peek()
			switch e {
			case 'd', 'D', 'w', 'W', 's', 'S', 'h', 'H':
				p.pos++
				sub := p.shorthand(e)
				sub.fold = false
				cc.addSub(sub)
				p.rejectRangeAfterValue()
			case 'p', 'P':
				p.pos++
				if p.peek() != '{' {
					p.classChar(cc, e)
					continue
				}
				sub := p.property(e == 'P')
				sub.fold = false
				cc.addSub(sub)
				p.rejectRangeAfterValue()
			default:
				r := p.escapedChar(true)
				p.classChar(cc, r)
				for _, extra := range p.pendingRunes {
					cc.addRange(extra, extra)
				}
				p.pendingRunes = nil
			}
		default:
			p.pos++
			p.classChar(cc, c)
		}
	}
}

// classChar adds r, or the range starting at r when a hyphen and an end follow.
func (p *parser) classChar(cc *charClass, lo rune) {
	if p.peek() == '-' && p.peekAt(1) != ']' && p.pos+1 < len(p.src) {
		save := p.pos
		p.pos++
		next := p.peek()
		var hi rune
		switch {
		case next == '[':
			if p.peekAt(1) == ':' {
				p.fail("char-class value at end of range")
			}
			p.pos = save
			cc.addRange(lo, lo)
			return
		case next == '\\':
			p.pos++
			e := p.peek()
			switch e {
			case 'd', 'D', 'w', 'W', 's', 'S', 'h', 'H':
				p.fail("char-class value at end of range")
			case 'p', 'P':
				if p.peekAt(1) == '{' {
					p.fail("char-class value at end of range")
				}
			}
			hi = p.escapedChar(true)
		case next == '&' && p.peekAt(1) == '&':
			p.pos = save
			cc.addRange(lo, lo)
			return
		default:
			p.pos++
			hi = next
		}
		if lo > hi {
			p.fail("empty range in char class")
		}
		cc.addRange(lo, hi)
		return
	}
	cc.addRange(lo, lo)
}

// rejectRangeAfterValue fails on "-x" right after a class value such as \d, which cannot start a range.
func (p *parser) rejectRangeAfterValue() {
	if p.peek() == '-' && p.pos+1 < len(p.src) && p.peekAt(1) != ']' {
		p.fail("unmatched range specifier in char-class")
	}
}

func (p *parser) posixBracket(cc *charClass) bool {
	if p.peekAt(1) != ':' {
		return false
	}
	i := p.pos + 2
	neg := false
	if i < len(p.src) && p.src[i] == '^' {
		neg = true
		i++
	}
	rest := string(p.src[i:])
	for name := range posixNames {
		if !strings.HasPrefix(rest, name+":]") {
			continue
		}
		f, _ := posixFunc(name, p.f.mode)
		sub := &charClass{neg: neg}
		if p.f.mode == rangeASCII {
			sub.addASCIIPred(f)
		} else {
			sub.addPred(f)
		}
		cc.addSub(sub)
		p.pos = i + len(name) + 2
		return true
	}
	scanned, colon := 0, false
	for j := i; j < len(p.src); j++ {
		c := p.src[j]
		if c == ':' {
			colon = true
			i = j
			break
		}
		if c == ']' {
			break
		}
		if c == '\\' {
			j++
		}
		scanned++
		if scanned > posixNameMaxLen {
			break
		}
	}
	if colon && i+1 < len(p.src) && p.src[i+1] == ']' {
		p.fail("invalid POSIX bracket type")
	}
	return false
}

const posixNameMaxLen = 20
