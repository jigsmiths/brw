package rubyre

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Options are Ruby's Regexp option bits, as passed to Regexp.new.
type Options int

const (
	IgnoreCase Options = 1
	Extended   Options = 2
	Multiline  Options = 4
)

// Error is a Regexp compile error, worded like Ruby's RegexpError.
type Error struct {
	Msg  string
	Src  string
	Opts Options
}

func (e *Error) Error() string { return e.Msg + ": " + Inspect(e.Src, e.Opts) }

type repMode int

const (
	repGreedy repMode = iota
	repLazy
	repPossessive
)

type assertKind int

const (
	assertBOL assertKind = iota
	assertEOL
	assertBOT
	assertEOT
	assertEOTNL
	assertWordB
	assertNotWordB
	assertSearchStart
)

type (
	node    any
	litNode struct {
		runes []rune
		fold  bool
	}
	anyNode   struct{ nl bool }
	setNode   struct{ cc *charClass }
	catNode   []node
	altNode   []node
	emptyNode struct{}
	groupNode struct {
		id   int
		name string
		body node
	}
	repeatNode struct {
		body     node
		min, max int
		infinite bool
		mode     repMode
	}
	assertNode struct {
		kind assertKind
		mode rangeMode
	}
	lookNode struct {
		body          node
		behind, negat bool
	}
	atomicNode  struct{ body node }
	backrefNode struct {
		nums     []int
		name     string
		fold     bool
		level    int
		hasLevel bool
	}
	condNode struct {
		num     int
		name    string
		yes, no node
		tooMany bool
	}
	callNode struct {
		num  int
		name string
	}
	ncGroup      struct{ body node }
	keepNode     struct{}
	absentNode   struct{ body node }
	graphemeNode struct{}
)

type flags struct {
	icase, ext, dotall bool
	mode               rangeMode
}

type parser struct {
	src     []rune
	text    string
	opts    Options
	pos     int
	f       flags
	groups  []*groupNode
	named   bool
	refs    []*backrefNode
	conds   []*condNode
	calls   []*callNode
	numRefs []int

	pendingRunes []rune
}

type parseFail struct{ err *Error }

func (p *parser) fail(msg string) { panic(parseFail{&Error{Msg: msg, Src: p.text, Opts: p.opts}}) }

func (p *parser) more() bool { return p.pos < len(p.src) }
func (p *parser) peek() rune {
	if p.pos < len(p.src) {
		return p.src[p.pos]
	}
	return 0
}
func (p *parser) peekAt(n int) rune {
	if p.pos+n < len(p.src) {
		return p.src[p.pos+n]
	}
	return 0
}
func (p *parser) hasPrefix(s string) bool {
	rs := []rune(s)
	if p.pos+len(rs) > len(p.src) {
		return false
	}
	for i, r := range rs {
		if p.src[p.pos+i] != r {
			return false
		}
	}
	return true
}

func parsePattern(src string, opts Options) (n node, groups []*groupNode, p *parser, err error) {
	p = &parser{src: []rune(src), text: src, opts: opts}
	p.f.icase = opts&IgnoreCase != 0
	p.f.ext = opts&Extended != 0
	p.f.dotall = opts&Multiline != 0
	defer func() {
		if r := recover(); r != nil {
			pf, ok := r.(parseFail)
			if !ok {
				panic(r)
			}
			err = pf.err
		}
	}()
	n = p.parseAlt()
	if p.more() {
		p.fail("unmatched close parenthesis")
	}
	p.finish()
	return n, p.groups, p, nil
}

// finish numbers groups the way Ruby does: once any group is named, plain groups stop capturing.
func (p *parser) finish() {
	next := 0
	for _, g := range p.groups {
		if p.named && g.name == "" {
			g.id = 0
			continue
		}
		next++
		g.id = next
	}
	if p.named && len(p.numRefs) > 0 {
		p.fail("numbered backref/call is not allowed. (use name)")
	}
}

func (p *parser) skipExtended() {
	if !p.f.ext {
		return
	}
	for p.more() {
		c := p.peek()
		switch c {
		case ' ', '\t', '\n', '\r', '\f', '\v':
			p.pos++
		case '#':
			for p.more() && p.peek() != '\n' {
				p.pos++
			}
		default:
			return
		}
	}
}

func (p *parser) parseAlt() node {
	var alts []node
	for {
		alts = append(alts, p.parseSeq())
		if p.more() && p.peek() == '|' {
			p.pos++
			continue
		}
		break
	}
	if len(alts) == 1 {
		return alts[0]
	}
	return altNode(alts)
}

func (p *parser) parseSeq() node {
	var items []node
	push := func(n node) {
		if l, ok := n.(*litNode); ok && len(items) > 0 {
			if prev, ok := items[len(items)-1].(*litNode); ok && prev.fold == l.fold {
				prev.runes = append(prev.runes, l.runes...)
				return
			}
		}
		items = append(items, n)
	}
	for {
		p.skipExtended()
		if !p.more() || p.peek() == '|' || p.peek() == ')' {
			break
		}
		if p.isolatedOptions() {
			rest := p.parseAlt()
			items = append(items, rest)
			break
		}
		atom := p.parseAtom()
		p.skipExtended()
		if l, ok := atom.(*litNode); ok && len(l.runes) > 1 && p.more() && isQuantifierStart(p) {
			last := len(l.runes) - 1
			push(&litNode{runes: l.runes[:last], fold: l.fold})
			atom = &litNode{runes: l.runes[last:], fold: l.fold}
		}
		atom = p.parseQuantifiers(atom)
		push(atom)
	}
	switch len(items) {
	case 0:
		return emptyNode{}
	case 1:
		return items[0]
	}
	return catNode(items)
}

// isolatedOptions consumes (?imx-imx) and reports true, leaving the options in effect to the end of the group.
func (p *parser) isolatedOptions() bool {
	if !p.hasPrefix("(?") {
		return false
	}
	i := p.pos + 2
	for i < len(p.src) && (p.src[i] == '-' || isOptionLetter(p.src[i])) {
		i++
	}
	if i >= len(p.src) || p.src[i] != ')' || i == p.pos+2 {
		return false
	}
	p.pos += 2
	p.applyOptions(')')
	p.pos++
	return true
}

func isOptionLetter(r rune) bool {
	return r == 'i' || r == 'm' || r == 'x' || r == 'a' || r == 'd' || r == 'u'
}

// applyOptions reads option letters up to the terminator without consuming it.
func (p *parser) applyOptions(term rune) {
	on := true
	for p.more() && p.peek() != term {
		switch c := p.peek(); c {
		case '-':
			on = false
		case 'i':
			p.f.icase = on
		case 'm':
			p.f.dotall = on
		case 'x':
			p.f.ext = on
		case 'a':
			if !on {
				p.fail("undefined group option")
			}
			p.f.mode = rangeASCII
		case 'u':
			if !on {
				p.fail("undefined group option")
			}
			p.f.mode = rangeUnicode
		case 'd':
			if !on {
				p.fail("undefined group option")
			}
			p.f.mode = rangeDefault
		default:
			p.fail("undefined group option")
		}
		p.pos++
	}
}

func isQuantifierStart(p *parser) bool {
	switch p.peek() {
	case '*', '+', '?':
		return true
	case '{':
		_, _, _, ok := p.peekInterval()
		return ok
	}
	return false
}

// peekInterval parses {n}, {n,}, {,m} and {n,m} without consuming; the length of the text is returned.
func (p *parser) peekInterval() (lo, hi int, size int, ok bool) {
	i := p.pos + 1
	readNum := func() (int, bool) {
		start := i
		n := 0
		for i < len(p.src) && p.src[i] >= '0' && p.src[i] <= '9' {
			n = min(n*10+int(p.src[i]-'0'), maxRepeat*10)
			i++
		}
		return n, i > start
	}
	lo, hasLo := readNum()
	hi = lo
	comma := false
	hasHi := hasLo
	if i < len(p.src) && p.src[i] == ',' {
		comma = true
		i++
		hi, hasHi = readNum()
	}
	if i >= len(p.src) || p.src[i] != '}' || (!hasLo && !hasHi) {
		return 0, 0, 0, false
	}
	i++
	if comma && !hasHi {
		hi = infiniteRepeat
	}
	return lo, hi, i - p.pos, true
}

const (
	maxRepeat      = 100000
	infiniteRepeat = -2

	charBell      = 0x07
	charBackspace = 0x08
	charEscape    = 0x1b
	charDelete    = 0x7f
	controlMask   = 0x9f

	nextLine           = 0x85
	lineSeparator      = 0x2028
	paragraphSeparator = 0x2029

	maxUnicodeDigits = 6
	firstSurrogate   = 0xd800
	lastSurrogate    = 0xdfff
)

func isSurrogate(r rune) bool { return r >= firstSurrogate && r <= lastSurrogate }

func (p *parser) parseQuantifiers(atom node) node {
	for {
		p.skipExtended()
		if !p.more() || !isQuantifierStart(p) {
			return atom
		}
		c := p.peek()
		var min, max int
		var infinite, isInterval bool
		switch c {
		case '*':
			p.pos++
			min, infinite = 0, true
		case '+':
			p.pos++
			min, infinite = 1, true
		case '?':
			p.pos++
			min, max = 0, 1
		default:
			lo, hi, size, _ := p.peekInterval()
			p.pos += size
			isInterval = true
			if lo > maxRepeat || hi > maxRepeat && hi != infiniteRepeat {
				p.fail("too big number for repeat range")
			}
			if hi != infiniteRepeat && lo > hi {
				p.fail("upper is smaller than lower in repeat range")
			}
			min, max, infinite = lo, hi, hi == infiniteRepeat
		}
		mode := repGreedy
		if p.more() && p.peek() == '?' {
			p.pos++
			mode = repLazy
			if isInterval && !infinite && min == max {
				// {n}? is an optional {n} in Ruby, not a lazy repeat.
				atom = &repeatNode{body: atom, min: min, max: max}
				atom = &repeatNode{body: atom, min: 0, max: 1}
				continue
			}
		} else if p.more() && p.peek() == '+' && !isInterval {
			p.pos++
			mode = repPossessive
		}
		atom = &repeatNode{body: atom, min: min, max: max, infinite: infinite, mode: mode}
	}
}

func (p *parser) parseAtom() node {
	c := p.peek()
	switch c {
	case '(':
		return p.parseGroup()
	case '[':
		p.pos++
		cc := p.parseClass(true)
		return &setNode{cc}
	case '.':
		p.pos++
		return &anyNode{nl: p.f.dotall}
	case '^':
		p.pos++
		return &assertNode{kind: assertBOL}
	case '$':
		p.pos++
		return &assertNode{kind: assertEOL}
	case '*', '+', '?':
		p.fail("target of repeat operator is not specified")
	case '{':
		if _, _, _, ok := p.peekInterval(); ok {
			p.fail("target of repeat operator is not specified")
		}
	case '\\':
		return p.parseEscape()
	}
	p.pos++
	return p.lit(c)
}

func (p *parser) lit(r rune) node {
	return &litNode{runes: []rune{r}, fold: p.f.icase}
}

func hasFold(r rune) bool {
	if _, ok := multiFold[r]; ok {
		return true
	}
	return unicode.SimpleFold(r) != r
}

// parseName reads a group name up to term; emptyAtEnd is the error Ruby raises when the pattern ends before any name.
func (p *parser) parseName(term rune, emptyAtEnd string) string {
	start := p.pos
	for p.more() && p.peek() != term {
		if p.peek() == ')' {
			p.fail("invalid group name <" + string(p.src[start:]) + ">")
		}
		p.pos++
	}
	name := string(p.src[start:p.pos])
	if !p.more() {
		if name == "" {
			p.fail(emptyAtEnd)
		}
		p.fail("invalid group name <" + name + ">")
	}
	p.pos++
	return name
}

func (p *parser) checkGroupName(name string) {
	if name == "" {
		p.fail("group name is empty")
	}
	if name[0] >= '0' && name[0] <= '9' {
		p.fail("invalid group name <" + name + ">")
	}
}

func (p *parser) group(g *groupNode) node {
	p.groups = append(p.groups, g)
	g.id = len(p.groups)
	g.body = p.parseGroupBody()
	return g
}

func (p *parser) parseGroupBody() node {
	saved := p.f
	body := p.parseAlt()
	p.f = saved
	if !p.more() || p.peek() != ')' {
		p.fail("end pattern with unmatched parenthesis")
	}
	p.pos++
	return body
}

func (p *parser) parseGroup() node {
	p.pos++ // (
	if p.peek() != '?' {
		return p.group(&groupNode{})
	}
	p.pos++
	c := p.peek()
	switch c {
	case ':':
		p.pos++
		return p.plainGroup()
	case '=', '!':
		p.pos++
		return &lookNode{body: p.parseGroupBody(), negat: c == '!'}
	case '>':
		p.pos++
		return &atomicNode{p.parseGroupBody()}
	case '~':
		p.pos++
		return &absentNode{p.parseGroupBody()}
	case '#':
		for p.more() && p.peek() != ')' {
			if p.peek() == '\\' {
				p.pos++
			}
			p.pos++
		}
		if !p.more() {
			p.fail("end pattern in group")
		}
		p.pos++
		return emptyNode{}
	case '<':
		if p.peekAt(1) == '=' || p.peekAt(1) == '!' {
			neg := p.peekAt(1) == '!'
			p.pos += 2
			return &lookNode{body: p.parseGroupBody(), behind: true, negat: neg}
		}
		p.pos++
		return p.namedGroup('>')
	case '\'':
		p.pos++
		return p.namedGroup('\'')
	case '(':
		return p.parseConditional()
	}
	if isOptionLetter(c) || c == '-' {
		saved := p.f
		p.applyOptions(':')
		if !p.more() {
			p.fail("end pattern in group")
		}
		p.pos++
		body := p.parseAlt()
		p.f = saved
		if !p.more() || p.peek() != ')' {
			p.fail("end pattern with unmatched parenthesis")
		}
		p.pos++
		return &ncGroup{body}
	}
	if !p.more() {
		p.fail("end pattern in group")
	}
	p.fail("undefined group option")
	return nil
}

func (p *parser) plainGroup() node { return &ncGroup{p.parseGroupBody()} }

func (p *parser) namedGroup(term rune) node {
	emptyAtEnd := "group name is empty"
	if term == '>' {
		emptyAtEnd = "end pattern with unmatched parenthesis"
	}
	name := p.parseName(term, emptyAtEnd)
	p.checkGroupName(name)
	p.named = true
	return p.group(&groupNode{name: name})
}

func (p *parser) parseConditional() node {
	p.pos++ // (
	c := &condNode{}
	switch {
	case p.peek() == '<' || p.peek() == '\'':
		term := '>'
		if p.peek() == '\'' {
			term = '\''
		}
		p.pos++
		name := p.parseName(term, "group name is empty")
		if n, ok := p.refNumber(name, false); ok {
			c.num = n
		} else {
			p.checkGroupName(name)
			c.name = name
		}
		if p.peek() != ')' {
			p.fail("invalid conditional pattern")
		}
		p.pos++
	case p.peek() >= '0' && p.peek() <= '9':
		start := p.pos
		for p.peek() >= '0' && p.peek() <= '9' {
			p.pos++
		}
		digits := string(p.src[start:p.pos])
		if !p.more() {
			p.fail("invalid group name <" + digits + ">")
		}
		n, _ := strconv.Atoi(digits)
		if n == 0 {
			p.fail("invalid group name <0>")
		}
		if p.peek() != ')' {
			p.fail("invalid conditional pattern")
		}
		p.pos++
		c.num = n
		p.numRefs = append(p.numRefs, n)
	default:
		p.fail("invalid conditional pattern")
	}
	saved := p.f
	body := p.parseAlt()
	p.f = saved
	if !p.more() || p.peek() != ')' {
		p.fail("end pattern with unmatched parenthesis")
	}
	p.pos++
	switch b := body.(type) {
	case altNode:
		c.tooMany = len(b) > 2
		c.yes, c.no = b[0], b[1]
	default:
		c.yes, c.no = body, emptyNode{}
	}
	p.conds = append(p.conds, c)
	return c
}

func (p *parser) parseEscape() node {
	p.pos++ // backslash
	if !p.more() {
		p.fail("too short escape sequence")
	}
	c := p.peek()
	p.pos++
	switch c {
	case 'A':
		return &assertNode{kind: assertBOT}
	case 'z':
		return &assertNode{kind: assertEOT}
	case 'Z':
		return &assertNode{kind: assertEOTNL}
	case 'b':
		return &assertNode{kind: assertWordB, mode: p.f.mode}
	case 'B':
		return &assertNode{kind: assertNotWordB, mode: p.f.mode}
	case 'G':
		return &assertNode{kind: assertSearchStart}
	case 'K':
		return keepNode{}
	case 'd', 'D', 'w', 'W', 's', 'S', 'h', 'H':
		return &setNode{p.shorthand(c)}
	case 'p', 'P':
		if p.peek() != '{' {
			return p.lit(c)
		}
		return &setNode{p.property(c == 'P')}
	case 'R':
		return &atomicNode{altNode{
			&litNode{runes: []rune("\r\n")},
			&setNode{&charClass{items: []classItem{
				{lo: '\n', hi: '\r'}, {lo: nextLine, hi: nextLine}, {lo: lineSeparator, hi: paragraphSeparator},
			}}},
		}}
	case 'X':
		return graphemeNode{}
	case 'k', 'g':
		if p.peek() != '<' && p.peek() != '\'' {
			return p.lit(c)
		}
		if c == 'k' {
			return p.parseNamedRef()
		}
		return p.parseCall()
	case '1', '2', '3', '4', '5', '6', '7', '8', '9':
		p.pos--
		start := p.pos
		n := 0
		for p.peek() >= '0' && p.peek() <= '9' {
			n = n*10 + int(p.peek()-'0')
			p.pos++
			if n > maxRepeat {
				p.fail("too big backref number")
			}
		}
		if n <= 9 || n <= len(p.groups) {
			p.numRefs = append(p.numRefs, n)
			b := &backrefNode{nums: []int{n}, fold: p.f.icase}
			p.refs = append(p.refs, b)
			return b
		}
		p.pos = start
		if c >= '8' {
			p.pos++
			return p.lit(c)
		}
		return p.lit(p.octal())
	}
	p.pos--
	r := p.escapedChar(false)
	runes := append([]rune{r}, p.pendingRunes...)
	p.pendingRunes = nil
	return &litNode{runes: runes, fold: p.f.icase}
}

func (p *parser) shorthand(c rune) *charClass {
	cc := &charClass{fold: p.f.icase}
	neg := c < 'a'
	switch c | 0x20 {
	case 'd', 'w', 's':
		kind := map[rune]ctypeKind{'d': ctDigit, 'w': ctWord, 's': ctSpace}[c|0x20]
		if p.f.mode == rangeUnicode {
			cc.addPred(ctypeFunc(kind, p.f.mode))
		} else {
			cc.addASCIIPred(ctypeFunc(kind, p.f.mode))
		}
	case 'h':
		cc.addASCIIPred(isHexDigit)
	}
	cc.neg = neg
	return cc
}

func (p *parser) property(neg bool) *charClass {
	p.pos++ // {
	start := p.pos
	for p.more() && p.peek() != '}' {
		p.pos++
	}
	if !p.more() {
		p.fail("invalid character property name {}")
	}
	name := string(p.src[start:p.pos])
	p.pos++
	if len(name) > 0 && name[0] == '^' {
		neg = !neg
		name = name[1:]
	}
	f, ok := propertyFunc(name)
	if !ok {
		p.fail("invalid character property name {" + name + "}")
	}
	cc := &charClass{neg: neg, fold: p.f.icase}
	cc.addPred(f)
	return cc
}

// refBracket reads <name> or 'name' after \k or \g, or reports false when no bracket follows.
func (p *parser) refBracket() (string, bool) {
	open := p.peek()
	if open != '<' && open != '\'' {
		return "", false
	}
	term := '>'
	if open == '\'' {
		term = '\''
	}
	p.pos++
	name := p.parseName(term, "group name is empty")
	if name == "" {
		p.fail("group name is empty")
	}
	return name, true
}

// refNumber resolves "3", "-2" and, for calls, "+1" to a group number.
func (p *parser) refNumber(s string, call bool) (int, bool) {
	body, sign := s, 0
	switch s[0] {
	case '-':
		body, sign = s[1:], -1
	case '+':
		if !call {
			return 0, false
		}
		body, sign = s[1:], 1
	}
	if body == "" || body[0] < '0' || body[0] > '9' {
		return 0, false
	}
	n, err := strconv.Atoi(body)
	if err != nil {
		p.fail("invalid group name <" + s + ">>")
	}
	switch sign {
	case 0:
		if n == 0 && !call {
			p.fail("invalid group name <" + s + ">>")
		}
	case -1:
		n = len(p.groups) + 1 - n
		if n <= 0 {
			p.fail("invalid backref number/name")
		}
	case 1:
		n = len(p.groups) + n
	}
	if n != 0 {
		p.numRefs = append(p.numRefs, n)
	}
	return n, true
}

func (p *parser) parseNamedRef() node {
	name, _ := p.refBracket()
	b := &backrefNode{fold: p.f.icase}
	p.refs = append(p.refs, b)
	if n, ok := p.refNumber(name, false); ok {
		b.nums = []int{n}
		return b
	}
	if i := strings.LastIndexAny(name, "+-"); i > 0 {
		level, err := strconv.Atoi(name[i+1:])
		if err != nil || name[i+1] < '0' || name[i+1] > '9' {
			p.fail("invalid group name <" + name + ">>")
		}
		if name[i] == '-' {
			level = -level
		}
		b.hasLevel, b.level = true, level
		name = name[:i]
	}
	p.checkGroupName(name)
	b.name = name
	return b
}

func (p *parser) parseCall() node {
	name, _ := p.refBracket()
	cn := &callNode{}
	if n, ok := p.refNumber(name, true); ok {
		cn.num = n
	} else {
		if strings.ContainsAny(name, "+-") {
			p.fail("invalid group name <" + name + ">>")
		}
		p.checkGroupName(name)
		cn.name = name
	}
	p.calls = append(p.calls, cn)
	return cn
}

func (p *parser) octal() rune {
	n := 0
	for i := 0; i < 3 && p.peek() >= '0' && p.peek() <= '7'; i++ {
		n = n*8 + int(p.peek()-'0')
		p.pos++
	}
	return rune(n)
}

func hexVal(r rune) int {
	switch {
	case r >= '0' && r <= '9':
		return int(r - '0')
	case r >= 'a' && r <= 'f':
		return int(r-'a') + 10
	case r >= 'A' && r <= 'F':
		return int(r-'A') + 10
	}
	return 0
}

// escapedChar reads the escape at p.pos (after the backslash) that denotes a single character.
func (p *parser) escapedChar(inClass bool) rune {
	c := p.peek()
	p.pos++
	switch c {
	case 't':
		return '\t'
	case 'n':
		return '\n'
	case 'r':
		return '\r'
	case 'f':
		return '\f'
	case 'v':
		return '\v'
	case 'a':
		return charBell
	case 'e':
		return charEscape
	case 'b':
		if inClass {
			return charBackspace
		}
	case '0', '1', '2', '3', '4', '5', '6', '7':
		p.pos--
		return p.octal()
	case 'x':
		return p.hexEscape()
	case 'u':
		return p.unicodeEscape()
	case 'c':
		return p.controlEscape()
	case 'C':
		if p.peek() == '-' {
			p.pos++
			return p.controlEscape()
		}
		p.fail("too short control escape")
	case 'M':
		p.fail("too short escaped multibyte character")
	}
	return c
}

func (p *parser) controlEscape() rune {
	if !p.more() {
		p.fail("too short control escape")
	}
	c := p.peek()
	p.pos++
	if c == '?' {
		return charDelete
	}
	if c == '\\' {
		c = p.escapedChar(false)
	}
	return c & controlMask
}

func (p *parser) hexEscape() rune {
	b := p.hexByte()
	if b < asciiLimit {
		return rune(b)
	}
	buf := []byte{byte(b)}
	for !utf8.FullRune(buf) {
		if p.peek() != '\\' || p.peekAt(1) != 'x' {
			break
		}
		save := p.pos
		p.pos += 2
		nb := p.hexByte()
		if nb < asciiLimit {
			p.pos = save
			break
		}
		buf = append(buf, byte(nb))
	}
	r, size := utf8.DecodeRune(buf)
	if r == utf8.RuneError || size != len(buf) {
		if !utf8.FullRune(buf) && (p.peek() != '\\' || p.peekAt(1) != 'x') {
			p.fail("too short escaped multibyte character")
		}
		p.fail("invalid multibyte escape")
	}
	return r
}

func (p *parser) hexByte() int {
	n, digits := 0, 0
	for digits < 2 && isHexDigit(p.peek()) {
		n = n*16 + hexVal(p.peek())
		p.pos++
		digits++
	}
	if digits == 0 {
		p.fail("invalid hex escape")
	}
	return n
}

func (p *parser) unicodeEscape() rune {
	if p.peek() == '{' {
		p.pos++
		for p.peek() == ' ' {
			p.pos++
		}
		if p.peek() == '}' || !p.more() {
			p.fail("invalid Unicode list")
		}
		var first rune
		for i := 0; ; i++ {
			for p.peek() == ' ' {
				p.pos++
			}
			if p.peek() == '}' {
				p.pos++
				break
			}
			n, digits := 0, 0
			for isHexDigit(p.peek()) {
				n = n*16 + hexVal(p.peek())
				p.pos++
				digits++
				if n > unicode.MaxRune*16 {
					n = unicode.MaxRune * 16
				}
			}
			if digits == 0 {
				p.fail("invalid Unicode list")
			}
			if digits > maxUnicodeDigits || n > unicode.MaxRune || isSurrogate(rune(n)) {
				p.fail("invalid Unicode range")
			}
			if i == 0 {
				first = rune(n)
			} else {
				p.pendingRunes = append(p.pendingRunes, rune(n))
			}
		}
		return first
	}
	n := 0
	if !p.more() {
		p.fail("too short escape sequence")
	}
	for range 4 {
		if !isHexDigit(p.peek()) {
			p.fail("invalid Unicode escape")
		}
		n = n*16 + hexVal(p.peek())
		p.pos++
	}
	if isSurrogate(rune(n)) {
		p.fail("invalid Unicode range")
	}
	return rune(n)
}
