package rubyre

import (
	"slices"
	"unicode"
)

type opcode uint8

const (
	opMatch opcode = iota
	opLit
	opLitFold
	opAny
	opAnyNL
	opSet
	opRun
	opSplit
	opJmp
	opSaveStart
	opSaveEnd
	opAssert
	opBackref
	opLookStart
	opLookEnd
	opAtomicStart
	opAtomicEnd
	opBack
	opEmptyStart
	opEmptyEnd
	opKeep
	opCond
	opCall
	opRet
	opGrapheme
	opAbsent
	opFail
)

type singleKind int

const (
	singleRune singleKind = iota
	singleAny
	singleAnyNL
	singleSet
)

// single is a pattern that always consumes exactly one character.
type single struct {
	kind singleKind
	r    rune
	cc   *charClass
}

func (s *single) match(text string, pos int) (int, bool) {
	if pos >= len(text) {
		return pos, false
	}
	r, w := rune(text[pos]), 1
	if r >= utf8RuneSelf {
		r, w = decodeRune(text[pos:])
	}
	switch s.kind {
	case singleRune:
		return pos + w, r == s.r
	case singleAny:
		return pos + w, r != '\n'
	case singleAnyNL:
		return pos + w, true
	}
	return pos + w, s.cc.has(r)
}

type inst struct {
	op       opcode
	x, y     int
	min, max int
	infinite bool
	mode     repMode
	reg      int
	s        string
	f        []rune
	one      single
	cc       *charClass
	kind     assertKind
	rmode    rangeMode
	nums     []int
	fold     bool
	neg      bool
	behind   bool
	simple   bool
	hasLevel bool
	level    int
	memo     int
	memoable bool
	sub      *program
}

type program struct {
	insts       []inst
	numGroups   int
	numRegs     int
	memoCount   int
	memoOK      bool
	groupNames  map[string][]int
	nameOrder   []string
	prefix      string
	anchoredBOT bool
	hasLevelRef bool
	first       byteSet
	useFirst    bool
	required    string
}

const maxProgram = 4 << 20

type compiler struct {
	p          *parser
	prog       *program
	callTarget map[int]bool
	callLabel  map[int]int
	callFix    []int
	inLook     bool
	lbNeg      bool
	inBehind   bool
	emptyDepth int
	callDepth  int
	root       node
	hasBackref bool
	hasCall    bool
	numRegs    int
	groupByID  map[int]*groupNode
	groupNames map[string][]int
}

func (c *compiler) fail(msg string) {
	panic(parseFail{&Error{Msg: msg, Src: c.p.text, Opts: c.p.opts}})
}

func (c *compiler) emit(i inst) int {
	if len(c.prog.insts) >= maxProgram {
		c.fail("too big number for repeat range")
	}
	c.prog.insts = append(c.prog.insts, i)
	return len(c.prog.insts) - 1
}

func (c *compiler) here() int { return len(c.prog.insts) }

func (c *compiler) newReg() int {
	c.numRegs++
	return c.numRegs - 1
}

func Compile(src string, opts Options) (re *Regexp, err error) {
	root, groups, p, err := parsePattern(src, opts)
	if err != nil {
		return nil, err
	}
	defer func() {
		if r := recover(); r != nil {
			pf, ok := r.(parseFail)
			if !ok {
				panic(r)
			}
			err = pf.err
			re = nil
		}
	}()
	c := &compiler{p: p, root: root, prog: &program{}, callTarget: map[int]bool{}, callLabel: map[int]int{}, groupByID: map[int]*groupNode{}, groupNames: map[string][]int{}}
	total := 0
	for _, g := range groups {
		if g.id > 0 {
			total++
			c.groupByID[g.id] = g
			if g.name != "" {
				if _, seen := c.groupNames[g.name]; !seen {
					c.prog.nameOrder = append(c.prog.nameOrder, g.name)
				}
				c.groupNames[g.name] = append(c.groupNames[g.name], g.id)
			}
		}
	}
	c.prog.numGroups = total
	c.prog.groupNames = c.groupNames
	c.resolve(root)
	c.checkRecursion(root)
	c.checkMandatoryRecursion(root)
	c.numRegs = total + 1
	c.hasCall = len(p.calls) > 0
	if c.callTarget[0] {
		call := c.emit(inst{op: opCall})
		c.emit(inst{op: opMatch})
		c.callLabel[0] = c.here()
		c.prog.insts[call].x = c.callLabel[0]
		c.node(root)
		c.emit(inst{op: opRet})
	} else {
		c.node(root)
		c.emit(inst{op: opMatch})
	}
	for id := range c.callTarget {
		if _, done := c.callLabel[id]; done {
			continue
		}
		g := c.groupByID[id]
		c.callLabel[id] = c.here()
		c.emit(inst{op: opSaveStart, reg: id})
		c.node(g.body)
		c.emit(inst{op: opSaveEnd, reg: id})
		c.emit(inst{op: opRet})
	}
	for _, at := range c.callFix {
		in := &c.prog.insts[at]
		in.x = c.callLabel[in.y]
	}
	c.prog.numRegs = c.numRegs
	c.prog.memoOK = !c.hasBackref && !c.hasCall
	c.analyze(root)
	return &Regexp{src: src, prog: c.prog, opts: opts}, nil
}

// resolve binds names and numbers in backreferences, conditionals and calls to final group numbers.
func (c *compiler) resolve(n node) {
	for _, b := range c.p.refs {
		if b.name != "" {
			ids, ok := c.groupNames[b.name]
			if !ok {
				c.fail("undefined name <" + b.name + "> reference")
			}
			b.nums = ids
		}
	}
	for _, cd := range c.p.conds {
		if cd.name != "" {
			if _, ok := c.groupNames[cd.name]; !ok {
				c.fail("undefined name <" + cd.name + "> reference")
			}
		}
	}
	for _, cl := range c.p.calls {
		var id int
		if cl.name != "" {
			ids, ok := c.groupNames[cl.name]
			if !ok {
				c.fail("undefined name <" + cl.name + "> reference")
			}
			if len(ids) > 1 {
				c.fail("multiplex defined name <" + cl.name + "> call")
			}
			id = ids[0]
		} else {
			id = cl.num
			if id != 0 && c.groupByID[id] == nil {
				c.fail("undefined group <" + itoa(id) + "> reference")
			}
		}
		cl.num = id
		cl.name = ""
		c.callTarget[id] = true
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

// checkRecursion rejects calls that can recurse without consuming a character.
func (c *compiler) checkRecursion(root node) {
	if len(c.p.calls) == 0 {
		return
	}
	edges := map[int][]int{}
	var nullable func(n node, from int, seen map[int]bool) bool
	var groupNullable func(id int, seen map[int]bool) bool
	groupBody := func(id int) node {
		if id == 0 {
			return root
		}
		return c.groupByID[id].body
	}
	groupNullable = func(id int, seen map[int]bool) bool {
		if seen[id] {
			return false
		}
		seen[id] = true
		defer delete(seen, id)
		return nullable(groupBody(id), -1, seen)
	}
	nullable = func(n node, from int, seen map[int]bool) bool {
		switch x := n.(type) {
		case *litNode:
			return len(x.runes) == 0
		case *anyNode, *setNode, graphemeNode:
			return false
		case catNode:
			for _, it := range x {
				if !nullable(it, from, seen) {
					return false
				}
			}
			return true
		case altNode:
			any := false
			for _, it := range x {
				if nullable(it, from, seen) {
					any = true
				}
			}
			return any
		case *groupNode:
			return nullable(x.body, from, seen)
		case *ncGroup:
			return nullable(x.body, from, seen)
		case *atomicNode:
			return nullable(x.body, from, seen)
		case *absentNode:
			return true
		case *repeatNode:
			b := nullable(x.body, from, seen)
			return x.min == 0 || b
		case *condNode:
			a := nullable(x.yes, from, seen)
			b := nullable(x.no, from, seen)
			return a || b
		case *callNode:
			if from >= 0 {
				edges[from] = append(edges[from], x.num)
			}
			return groupNullable(x.num, seen)
		case *lookNode:
			nullable(x.body, from, seen)
			return true
		}
		return true
	}
	// edges: group -> groups called before any character is consumed.
	var collect func(n node, from int) bool
	collect = func(n node, from int) bool {
		switch x := n.(type) {
		case *callNode:
			edges[from] = append(edges[from], x.num)
			return groupNullable(x.num, map[int]bool{})
		case catNode:
			for _, it := range x {
				if !collect(it, from) {
					return false
				}
			}
			return true
		case altNode:
			any := false
			for _, it := range x {
				if collect(it, from) {
					any = true
				}
			}
			return any
		case *groupNode:
			return collect(x.body, from)
		case *ncGroup:
			return collect(x.body, from)
		case *atomicNode:
			return collect(x.body, from)
		case *lookNode:
			collect(x.body, from)
			return true
		case *repeatNode:
			b := collect(x.body, from)
			return x.min == 0 || b
		case *condNode:
			a := collect(x.yes, from)
			b := collect(x.no, from)
			return a || b
		}
		return nullable(n, from, map[int]bool{})
	}
	ids := []int{0}
	for id := range c.groupByID {
		ids = append(ids, id)
	}
	for _, id := range ids {
		collect(groupBody(id), id)
	}
	state := map[int]int{}
	var visit func(id int) bool
	visit = func(id int) bool {
		state[id] = 1
		for _, to := range edges[id] {
			if state[to] == 1 {
				return true
			}
			if state[to] == 0 && visit(to) {
				return true
			}
		}
		state[id] = 2
		return false
	}
	for _, id := range ids {
		if state[id] == 0 && visit(id) {
			c.fail("never ending recursion")
		}
	}
}

func (c *compiler) singleOf(n node) (single, bool) {
	switch x := n.(type) {
	case *litNode:
		if len(x.runes) != 1 {
			return single{}, false
		}
		r := x.runes[0]
		if x.fold && hasFold(r) {
			if _, multi := multiFold[r]; multi {
				return single{}, false
			}
			cc := &charClass{fold: true}
			cc.addRange(r, r)
			cc.build()
			return single{kind: singleSet, cc: cc}, true
		}
		return single{kind: singleRune, r: r}, true
	case *anyNode:
		if x.nl {
			return single{kind: singleAnyNL}, true
		}
		return single{kind: singleAny}, true
	case *setNode:
		if !c.inBehind && len(c.multiFoldAlts(x.cc)) > 0 {
			return single{}, false
		}
		x.cc.build()
		return single{kind: singleSet, cc: x.cc}, true
	case *ncGroup:
		return c.singleOf(x.body)
	}
	return single{}, false
}

func foldRune(r rune) []rune {
	if s, ok := multiFold[r]; ok {
		out := make([]rune, 0, 3)
		for _, x := range s {
			out = append(out, canonFold(x))
		}
		return out
	}
	return []rune{canonFold(r)}
}

func canonFold(r rune) rune {
	min := r
	for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
		if f < min {
			min = f
		}
	}
	return min
}

func foldString(rs []rune) []rune {
	out := make([]rune, 0, len(rs))
	for _, r := range rs {
		out = append(out, foldRune(r)...)
	}
	return out
}

func (c *compiler) node(n node) {
	switch x := n.(type) {
	case emptyNode:
	case *litNode:
		c.literal(x)
	case *anyNode:
		if x.nl {
			c.emit(inst{op: opAnyNL})
		} else {
			c.emit(inst{op: opAny})
		}
	case *setNode:
		c.set(x.cc)
	case catNode:
		for _, it := range x {
			c.node(it)
		}
	case altNode:
		c.alt(x)
	case *ncGroup:
		c.node(x.body)
	case *groupNode:
		c.group(x)
	case *repeatNode:
		c.repeat(x)
	case *assertNode:
		c.emit(inst{op: opAssert, kind: x.kind, rmode: x.mode})
	case *lookNode:
		c.look(x)
	case *atomicNode:
		c.emit(inst{op: opAtomicStart})
		saved := c.inLook
		c.node(x.body)
		c.inLook = saved
		c.emit(inst{op: opAtomicEnd})
	case *backrefNode:
		c.backref(x)
	case *condNode:
		c.cond(x)
	case *callNode:
		at := c.emit(inst{op: opCall, y: x.num})
		c.callFix = append(c.callFix, at)
	case keepNode:
		c.emit(inst{op: opKeep, reg: c.keepReg()})
	case *absentNode:
		c.absent(x)
	case graphemeNode:
		c.emit(inst{op: opGrapheme})
	default:
		c.fail("unsupported pattern")
	}
}

func (c *compiler) keepReg() int { return 0 }

func (c *compiler) set(cc *charClass) {
	cc.build()
	var alts [][]rune
	if !c.inBehind {
		alts = c.multiFoldAlts(cc)
	}
	if len(alts) == 0 {
		c.emit(inst{op: opSet, cc: cc})
		return
	}
	var jumps []int
	split := c.emit(inst{op: opSplit})
	c.prog.insts[split].x = c.here()
	c.emit(inst{op: opSet, cc: cc})
	jumps = append(jumps, c.emit(inst{op: opJmp}))
	for i, a := range alts {
		c.prog.insts[split].y = c.here()
		if i < len(alts)-1 {
			split = c.emit(inst{op: opSplit})
			c.prog.insts[split].x = c.here()
		}
		c.emit(inst{op: opLitFold, f: a})
		if i < len(alts)-1 {
			jumps = append(jumps, c.emit(inst{op: opJmp}))
		}
	}
	for _, j := range jumps {
		c.prog.insts[j].x = c.here()
	}
}

func (c *compiler) literal(l *litNode) {
	plain := !l.fold
	if l.fold {
		plain = !slices.ContainsFunc(l.runes, hasFold)
	}
	if plain {
		c.emit(inst{op: opLit, s: string(l.runes)})
		return
	}
	c.emit(inst{op: opLitFold, f: foldString(l.runes), simple: c.inBehind})
}

func (c *compiler) alt(a altNode) {
	var jumps []int
	for i, alt := range a {
		if i == len(a)-1 {
			c.node(alt)
			break
		}
		split := c.emit(inst{op: opSplit, memo: c.newMemo(), memoable: c.canMemo()})
		c.prog.insts[split].x = c.here()
		c.node(alt)
		jumps = append(jumps, c.emit(inst{op: opJmp}))
		c.prog.insts[split].y = c.here()
	}
	for _, j := range jumps {
		c.prog.insts[j].x = c.here()
	}
}

// canMemo reports whether states at the current point depend only on the program counter and position.
func (c *compiler) canMemo() bool { return !c.inLook && c.emptyDepth == 0 }

func (c *compiler) newMemo() int {
	c.prog.memoCount++
	return c.prog.memoCount - 1
}

func (c *compiler) group(g *groupNode) {
	if g.id == 0 {
		c.node(g.body)
		return
	}
	if !c.callTarget[g.id] {
		c.emit(inst{op: opSaveStart, reg: g.id})
		c.node(g.body)
		c.emit(inst{op: opSaveEnd, reg: g.id})
		return
	}
	call := c.emit(inst{op: opCall, y: g.id})
	c.callFix = append(c.callFix, call)
	jmp := c.emit(inst{op: opJmp})
	c.callLabel[g.id] = c.here()
	c.emit(inst{op: opSaveStart, reg: g.id})
	c.node(g.body)
	c.emit(inst{op: opSaveEnd, reg: g.id})
	c.emit(inst{op: opRet})
	c.prog.insts[jmp].x = c.here()
}

func (c *compiler) checkGroupNumbers(nums []int) {
	for _, n := range nums {
		if n > c.prog.numGroups {
			c.fail("invalid backref number/name")
		}
	}
}

func (c *compiler) backref(x *backrefNode) {
	c.hasBackref = true
	c.checkGroupNumbers(x.nums)
	if x.hasLevel {
		c.prog.hasLevelRef = true
	}
	c.emit(inst{op: opBackref, nums: x.nums, fold: x.fold, hasLevel: x.hasLevel, level: x.level})
}

func (c *compiler) cond(x *condNode) {
	c.hasBackref = true
	nums := []int{x.num}
	if x.name != "" {
		nums = c.groupNames[x.name]
	}
	c.checkGroupNumbers(nums)
	if x.tooMany {
		c.fail("invalid conditional pattern")
	}
	cond := c.emit(inst{op: opCond, nums: nums})
	c.node(x.yes)
	jmp := c.emit(inst{op: opJmp})
	c.prog.insts[cond].x = c.here()
	c.node(x.no)
	c.prog.insts[jmp].x = c.here()
}

func (c *compiler) look(x *lookNode) {
	saved, savedBehind := c.inLook, c.inBehind
	c.inLook, c.inBehind = true, x.behind
	defer func() { c.inLook, c.inBehind = saved, savedBehind }()
	start := c.emit(inst{op: opLookStart, neg: x.negat})
	if !x.behind {
		c.node(x.body)
	} else {
		alts, ok := c.behindAlternatives(x)
		if !ok {
			c.fail("invalid pattern in look-behind")
		}
		var jumps []int
		for i, a := range alts {
			if i < len(alts)-1 {
				split := c.emit(inst{op: opSplit})
				c.prog.insts[split].x = c.here()
				c.emit(inst{op: opBack, min: a.length})
				c.node(a.n)
				jumps = append(jumps, c.emit(inst{op: opJmp}))
				c.prog.insts[split].y = c.here()
				continue
			}
			c.emit(inst{op: opBack, min: a.length})
			c.node(a.n)
		}
		for _, j := range jumps {
			c.prog.insts[j].x = c.here()
		}
	}
	c.emit(inst{op: opLookEnd, neg: x.negat, behind: x.behind})
	c.prog.insts[start].x = c.here()
}

func (c *compiler) absent(x *absentNode) {
	sub := &compiler{p: c.p, prog: &program{numGroups: c.prog.numGroups}, callTarget: c.callTarget, callLabel: map[int]int{}, groupByID: c.groupByID, groupNames: c.groupNames, numRegs: c.numRegs, inLook: true}
	sub.node(x.body)
	sub.emit(inst{op: opMatch})
	sub.prog.numRegs = sub.numRegs
	c.numRegs = sub.numRegs
	c.hasBackref = true
	c.emit(inst{op: opAbsent, sub: sub.prog})
}

func (c *compiler) nullable(n node) bool {
	switch x := n.(type) {
	case *litNode:
		return len(x.runes) == 0
	case *anyNode, *setNode, graphemeNode:
		return false
	case catNode:
		for _, it := range x {
			if !c.nullable(it) {
				return false
			}
		}
		return true
	case altNode:
		return slices.ContainsFunc(x, c.nullable)
	case *groupNode:
		return c.nullable(x.body)
	case *ncGroup:
		return c.nullable(x.body)
	case *atomicNode:
		return c.nullable(x.body)
	case *repeatNode:
		return x.min == 0 || c.nullable(x.body)
	case *callNode, *backrefNode, *condNode:
		return true
	}
	return true
}

const expandStringMax = 100

// repeat compiles x{n,m}. Like Onigmo it first fuses the mandatory copies of a literal into one string, so
// that case-insensitive "s{2}" can match "ß".
func (c *compiler) repeat(r *repeatNode) {
	if lit, ok := unwrapGroups(r.body).(*litNode); ok && r.min >= 2 && len(lit.runes)*r.min <= expandStringMax {
		fused := &litNode{fold: lit.fold}
		for i := 0; i < r.min; i++ {
			fused.runes = append(fused.runes, lit.runes...)
		}
		c.node(fused)
		if r.infinite || r.max > r.min {
			c.repeat(&repeatNode{body: lit, min: 0, max: r.max - r.min, infinite: r.infinite, mode: r.mode})
		}
		return
	}
	if s, ok := c.singleOf(r.body); ok {
		c.emit(inst{op: opRun, one: s, min: r.min, max: r.max, infinite: r.infinite, mode: r.mode, memo: c.newMemo(), memoable: c.canMemo()})
		return
	}
	if r.mode == repPossessive {
		c.emit(inst{op: opAtomicStart})
		c.repeatLoop(r, repGreedy)
		c.emit(inst{op: opAtomicEnd})
		return
	}
	c.repeatLoop(r, r.mode)
}

func (c *compiler) repeatLoop(r *repeatNode, mode repMode) {
	for i := 0; i < r.min; i++ {
		c.node(r.body)
	}
	pref := func(split int, body, exit int) {
		if mode == repLazy {
			c.prog.insts[split].x, c.prog.insts[split].y = exit, body
		} else {
			c.prog.insts[split].x, c.prog.insts[split].y = body, exit
		}
	}
	if r.infinite {
		empty := c.nullable(r.body)
		top := c.here()
		split := c.emit(inst{op: opSplit, memo: c.newMemo(), memoable: c.canMemo()})
		bodyStart := c.here()
		reg := 0
		if empty {
			reg = c.newReg()
			c.emit(inst{op: opEmptyStart, reg: reg})
			c.emptyDepth++
		}
		c.node(r.body)
		var check int
		if empty {
			c.emptyDepth--
			check = c.emit(inst{op: opEmptyEnd, reg: reg})
		}
		c.emit(inst{op: opJmp, x: top})
		exit := c.here()
		if empty {
			c.prog.insts[check].x = exit
		}
		pref(split, bodyStart, exit)
		return
	}
	var splits []int
	for i := r.min; i < r.max; i++ {
		split := c.emit(inst{op: opSplit, memo: c.newMemo(), memoable: c.canMemo()})
		splits = append(splits, split)
		c.node(r.body)
		_ = i
	}
	exit := c.here()
	for _, s := range splits {
		pref(s, s+1, exit)
	}
}

// analyze finds a literal prefix, anchoring and the possible first bytes to speed up searching.
func (c *compiler) analyze(root node) {
	if !c.hasCall && !c.callTarget[0] {
		c.prog.required = requiredLiteral(root)
		var set byteSet
		if nullable, ok := c.firstSet(root, &set); ok && !nullable {
			c.prog.first, c.prog.useFirst = set, true
		}
	}
	first := root
	for {
		switch x := first.(type) {
		case catNode:
			first = x[0]
			continue
		case *ncGroup:
			first = x.body
			continue
		case *groupNode:
			first = x.body
			continue
		}
		break
	}
	switch x := first.(type) {
	case *litNode:
		if !x.fold && !c.hasCall && !c.callTarget[0] {
			c.prog.prefix = string(x.runes)
		}
	case *assertNode:
		if x.kind == assertBOT && !c.callTarget[0] {
			c.prog.anchoredBOT = true
		}
	}
}
