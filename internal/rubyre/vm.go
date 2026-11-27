package rubyre

import (
	"errors"
	"slices"
	"strings"
	"unicode/utf8"
)

const utf8RuneSelf = utf8.RuneSelf

func decodeRune(s string) (rune, int) { return utf8.DecodeRuneInString(s) }

// ErrStepLimit is returned when a match needs more work than the engine allows.
var ErrStepLimit = errors.New("regexp match exceeded the step limit")

// baseStepLimit is a variable so tests can make the limit cheap to reach.
var baseStepLimit = 100_000_000

const (
	stepLimitPerByte = 200
	memoThresholdMin = 4096
	memoThresholdPer = 8
	maxMemoBits      = 1 << 31
	maxCallDepth     = 100_000
)

type span struct {
	s, e int
	ok   bool
}

type callFrame struct {
	ret    int
	parent *callFrame
	depth  int
}

type frameKind uint8

const (
	fBranch frameKind = iota
	fUndoCap
	fUndoReg
	fUndoLevel
	fRunGreedy
	fRunLazy
	fAtomic
	fLookPos
	fLookNeg
)

type frame struct {
	kind frameKind
	pc   int
	pos  int
	a    int
	n    int
	old  span
	cs   *callFrame
}

type vm struct {
	prog     *program
	text     string
	searchAt int
	caps     []span
	regs     []int
	stack    []frame
	cs       *callFrame

	levelCaps map[levelKey]span
	steps     int
	limit     int

	backtracks int
	memoOn     bool
	memo       []uint64
	memoStride int
	memoThresh int
}

func newVM(prog *program, text string, searchAt int) *vm {
	m := &vm{prog: prog, text: text, searchAt: searchAt}
	m.caps = make([]span, prog.numGroups+1)
	m.regs = make([]int, prog.numRegs)
	m.limit = baseStepLimit + stepLimitPerByte*len(text)
	m.memoStride = len(text) + 1
	m.memoThresh = max(memoThresholdMin, memoThresholdPer*len(text))
	return m
}

func (m *vm) visited(id, pos int) bool {
	bit := id*m.memoStride + pos
	w, b := bit>>6, uint(bit&63)
	if m.memo[w]&(1<<b) != 0 {
		return true
	}
	m.memo[w] |= 1 << b
	return false
}

func (m *vm) enableMemo() {
	m.memoOn = false
	if !m.prog.memoOK || m.prog.memoCount == 0 {
		return
	}
	bits := m.prog.memoCount * m.memoStride
	if bits <= 0 || bits > maxMemoBits {
		return
	}
	m.memo = make([]uint64, (bits+63)/64)
	m.memoOn = true
}

func prevRune(text string, pos int) int {
	_, w := utf8.DecodeLastRuneInString(text[:pos])
	return pos - w
}

func (m *vm) setReg(i, v int) {
	m.stack = append(m.stack, frame{kind: fUndoReg, a: i, old: span{s: m.regs[i]}})
	m.regs[i] = v
}

func (m *vm) setCap(i int, v span) {
	m.stack = append(m.stack, frame{kind: fUndoCap, a: i, old: m.caps[i]})
	m.caps[i] = v
}

func (m *vm) push(kind frameKind, pc, pos int) {
	m.stack = append(m.stack, frame{kind: kind, pc: pc, pos: pos, cs: m.cs})
}

func isMark(k frameKind) bool { return k == fAtomic || k == fLookPos || k == fLookNeg }

func (m *vm) topMark() frame {
	i := len(m.stack) - 1
	for !isMark(m.stack[i].kind) {
		i--
	}
	return m.stack[i]
}

// cut drops every choice point above the topmost marker but keeps undo records, and returns the marker.
func (m *vm) cut() frame {
	i := len(m.stack) - 1
	for !isMark(m.stack[i].kind) {
		i--
	}
	mark := m.stack[i]
	w := i
	for j := i + 1; j < len(m.stack); j++ {
		if k := m.stack[j].kind; k == fUndoCap || k == fUndoReg || k == fUndoLevel {
			m.stack[w] = m.stack[j]
			w++
		}
	}
	m.stack = m.stack[:w]
	return mark
}

func (m *vm) isWordAt(pos int, before bool, f func(rune) bool) bool {
	if before {
		if pos == 0 {
			return false
		}
		r, _ := utf8.DecodeLastRuneInString(m.text[:pos])
		return f(r)
	}
	if pos >= len(m.text) {
		return false
	}
	r, _ := utf8.DecodeRuneInString(m.text[pos:])
	return f(r)
}

func (m *vm) assert(in *inst, pos int) bool {
	t := m.text
	switch in.kind {
	case assertBOL:
		return pos == 0 || t[pos-1] == '\n' && pos != len(t)
	case assertEOL:
		return pos == len(t) || t[pos] == '\n'
	case assertBOT:
		return pos == 0
	case assertEOT:
		return pos == len(t)
	case assertEOTNL:
		return pos == len(t) || pos == len(t)-1 && t[pos] == '\n'
	case assertSearchStart:
		return pos == m.searchAt
	}
	f := wordBoundaryFunc(in.rmode)
	b := m.isWordAt(pos, true, f) != m.isWordAt(pos, false, f)
	if in.kind == assertNotWordB {
		return !b
	}
	return b
}

// matchFold matches folded pattern runes f; simple limits the text to one-to-one case folding, as Ruby does in a look-behind.
func (m *vm) matchFold(f []rune, pos int, simple bool) (int, bool) {
	j := 0
	for j < len(f) {
		if pos >= len(m.text) {
			return pos, false
		}
		r, w := decodeRune(m.text[pos:])
		pos += w
		folded := []rune{canonFold(r)}
		if !simple {
			folded = foldRune(r)
		}
		for _, x := range folded {
			if j >= len(f) || f[j] != x {
				return pos, false
			}
			j++
		}
	}
	return pos, true
}

type levelKey struct{ group, depth int }

func (m *vm) depth() int {
	if m.cs == nil {
		return 0
	}
	return m.cs.depth
}

// setLevelCap records a capture per call depth, which backreferences with a nest level read.
func (m *vm) setLevelCap(group int, s span) {
	if m.levelCaps == nil {
		m.levelCaps = map[levelKey]span{}
	}
	k := levelKey{group, m.depth()}
	m.stack = append(m.stack, frame{kind: fUndoLevel, a: group, n: k.depth, old: m.levelCaps[k]})
	m.levelCaps[k] = s
}

func (m *vm) backref(in *inst, pos int) (int, bool) {
	for _, v := range slices.Backward(in.nums) {
		c := m.caps[v]
		if in.hasLevel {
			c = m.levelCaps[levelKey{v, m.depth() + in.level}]
		}
		if !c.ok {
			continue
		}
		sub := m.text[c.s:c.e]
		if !in.fold {
			if strings.HasPrefix(m.text[pos:], sub) {
				return pos + len(sub), true
			}
			continue
		}
		if np, ok := m.matchFold(foldString([]rune(sub)), pos, false); ok {
			return np, true
		}
	}
	return pos, false
}

func (m *vm) run(pc, pos int) (int, bool, error) {
	insts := m.prog.insts
	text := m.text
	failed := false
	for {
		m.steps++
		if m.steps > m.limit {
			return 0, false, ErrStepLimit
		}
		if failed {
			failed = false
			resumed := false
			for len(m.stack) > 0 && !resumed {
				f := m.stack[len(m.stack)-1]
				m.stack = m.stack[:len(m.stack)-1]
				m.backtracks++
				if !m.memoOn && m.prog.memoOK && m.backtracks > m.memoThresh {
					m.backtracks = 0
					m.enableMemo()
					m.memoThresh = 1 << 62
				}
				switch f.kind {
				case fUndoCap:
					m.caps[f.a] = f.old
				case fUndoReg:
					m.regs[f.a] = f.old.s
				case fUndoLevel:
					m.levelCaps[levelKey{f.a, f.n}] = f.old
				case fBranch:
					pc, pos, m.cs = f.pc, f.pos, f.cs
					resumed = true
				case fLookNeg:
					pc, pos, m.cs = f.pc, f.pos, f.cs
					resumed = true
				case fRunGreedy:
					in := &insts[f.pc]
					cur := f.pos
					for cur > f.a {
						cur = prevRune(text, cur)
						if m.memoOn && in.memoable && m.visited(in.memo, cur) {
							continue
						}
						if cur > f.a {
							m.stack = append(m.stack, frame{kind: fRunGreedy, pc: f.pc, pos: cur, a: f.a, cs: f.cs})
						}
						pc, pos, m.cs = f.pc+1, cur, f.cs
						resumed = true
						break
					}
				case fRunLazy:
					in := &insts[f.pc]
					for in.infinite || f.n < in.max {
						np, ok := in.one.match(text, f.pos)
						if !ok {
							break
						}
						f.pos, f.n = np, f.n+1
						if m.memoOn && in.memoable && m.visited(in.memo, np) {
							continue
						}
						m.stack = append(m.stack, frame{kind: fRunLazy, pc: f.pc, pos: np, n: f.n, cs: f.cs})
						pc, pos, m.cs = f.pc+1, np, f.cs
						resumed = true
						break
					}
				}
			}
			if !resumed {
				return 0, false, nil
			}
			continue
		}
		in := &insts[pc]
		switch in.op {
		case opMatch:
			return pos, true, nil
		case opLit:
			if !strings.HasPrefix(text[pos:], in.s) {
				failed = true
				continue
			}
			pos += len(in.s)
			pc++
		case opLitFold:
			np, ok := m.matchFold(in.f, pos, in.simple)
			if !ok {
				failed = true
				continue
			}
			pos = np
			pc++
		case opAny, opAnyNL:
			if pos >= len(text) || in.op == opAny && text[pos] == '\n' {
				failed = true
				continue
			}
			if text[pos] < utf8RuneSelf {
				pos++
			} else {
				_, w := decodeRune(text[pos:])
				pos += w
			}
			pc++
		case opSet:
			if pos >= len(text) {
				failed = true
				continue
			}
			r, w := rune(text[pos]), 1
			if r >= utf8RuneSelf {
				r, w = decodeRune(text[pos:])
			}
			if !in.cc.has(r) {
				failed = true
				continue
			}
			pos += w
			pc++
		case opRun:
			if m.runStep(in, pc, &pos) {
				pc++
			} else {
				failed = true
			}
		case opSplit:
			if m.memoOn && in.memoable && m.visited(in.memo, pos) {
				failed = true
				continue
			}
			m.push(fBranch, in.y, pos)
			pc = in.x
		case opJmp:
			pc = in.x
		case opFail:
			failed = true
		case opSaveStart:
			m.setReg(in.reg, pos)
			pc++
		case opSaveEnd:
			s := span{s: m.regs[in.reg], e: pos, ok: true}
			m.setCap(in.reg, s)
			if m.prog.hasLevelRef {
				m.setLevelCap(in.reg, s)
			}
			pc++
		case opAssert:
			if !m.assert(in, pos) {
				failed = true
				continue
			}
			pc++
		case opBackref:
			np, ok := m.backref(in, pos)
			if !ok {
				failed = true
				continue
			}
			pos = np
			pc++
		case opCond:
			set := false
			for _, n := range in.nums {
				if m.caps[n].ok {
					set = true
				}
			}
			if set {
				pc++
			} else {
				pc = in.x
			}
		case opAtomicStart:
			m.push(fAtomic, 0, pos)
			pc++
		case opAtomicEnd:
			m.cut()
			pc++
		case opLookStart:
			if in.neg {
				m.push(fLookNeg, in.x, pos)
			} else {
				m.push(fLookPos, 0, pos)
			}
			pc++
		case opLookEnd:
			if in.behind && pos != m.topMark().pos {
				failed = true
				continue
			}
			mark := m.cut()
			if in.neg {
				failed = true
				continue
			}
			pos = mark.pos
			pc++
		case opBack:
			ok := true
			for i := 0; i < in.min; i++ {
				if pos == 0 {
					ok = false
					break
				}
				pos = prevRune(text, pos)
			}
			if !ok {
				failed = true
				continue
			}
			pc++
		case opEmptyStart:
			m.setReg(in.reg, pos)
			pc++
		case opEmptyEnd:
			if m.regs[in.reg] == pos {
				pc = in.x
			} else {
				pc++
			}
		case opKeep:
			m.setReg(0, pos)
			pc++
		case opCall:
			depth := 1
			if m.cs != nil {
				depth = m.cs.depth + 1
			}
			if depth > maxCallDepth {
				return 0, false, ErrStepLimit
			}
			m.cs = &callFrame{ret: pc + 1, parent: m.cs, depth: depth}
			pc = in.x
		case opRet:
			pc = m.cs.ret
			m.cs = m.cs.parent
		case opGrapheme:
			if pos >= len(text) {
				failed = true
				continue
			}
			pos = graphemeEnd(text, pos)
			pc++
		case opAbsent:
			end, ok, err := m.absentEnd(in, pos)
			if err != nil {
				return 0, false, err
			}
			if !ok {
				failed = true
				continue
			}
			if end > pos {
				m.stack = append(m.stack, frame{kind: fRunGreedy, pc: pc, pos: end, a: pos, cs: m.cs})
			}
			pos = end
			pc++
		}
	}
}

// runStep matches a repeated single character at *pos and leaves backtracking frames for it.
func (m *vm) runStep(in *inst, pc int, pos *int) bool {
	text := m.text
	p := *pos
	for i := 0; i < in.min; i++ {
		np, ok := in.one.match(text, p)
		if !ok {
			return false
		}
		p = np
	}
	lo := p
	count := in.min
	if in.mode == repLazy {
		if m.memoOn && in.memoable && m.visited(in.memo, p) {
			// Already explored: go straight to the next extension.
			np, ok := m.extendLazy(in, pc, p, count)
			if !ok {
				return false
			}
			*pos = np
			return true
		}
		if in.infinite || count < in.max {
			m.stack = append(m.stack, frame{kind: fRunLazy, pc: pc, pos: p, n: count, cs: m.cs})
		}
		*pos = p
		return true
	}
	for in.infinite || count < in.max {
		np, ok := in.one.match(text, p)
		if !ok {
			break
		}
		p = np
		count++
	}
	if in.mode == repPossessive {
		*pos = p
		return true
	}
	for m.memoOn && in.memoable && m.visited(in.memo, p) {
		if p == lo {
			return false
		}
		p = prevRune(text, p)
	}
	if p > lo {
		m.stack = append(m.stack, frame{kind: fRunGreedy, pc: pc, pos: p, a: lo, cs: m.cs})
	}
	*pos = p
	return true
}

// extendLazy consumes one more character for a lazy run whose current position was already explored.
func (m *vm) extendLazy(in *inst, pc, p, count int) (int, bool) {
	for in.infinite || count < in.max {
		np, ok := in.one.match(m.text, p)
		if !ok {
			return 0, false
		}
		p = np
		count++
		if m.memoOn && in.memoable && m.visited(in.memo, p) {
			continue
		}
		if in.infinite || count < in.max {
			m.stack = append(m.stack, frame{kind: fRunLazy, pc: pc, pos: p, n: count, cs: m.cs})
		}
		return p, true
	}
	return 0, false
}

// absentEnd finds the longest end such that text[pos:end] holds no match of the absent body.
func (m *vm) absentEnd(in *inst, pos int) (int, bool, error) {
	text := m.text
	limit := len(text)
	for e := pos; e <= len(text); e++ {
		if e < len(text) && !utf8.RuneStart(text[e]) {
			continue
		}
		found, err := absentMatchesWithin(in.sub, text[:e], pos)
		if err != nil {
			return 0, false, err
		}
		if found {
			if e == pos {
				// Ruby lets an absent operator over an empty-matching body match only at the end of the text.
				return pos, pos == len(text), nil
			}
			limit = prevRune(text, e)
			break
		}
	}
	return limit, true, nil
}

func absentMatchesWithin(sub *program, text string, from int) (bool, error) {
	for s := from; s <= len(text); {
		sm := newVM(sub, text, from)
		_, ok, err := sm.run(0, s)
		if err != nil {
			return false, err
		}
		if ok {
			return true, nil
		}
		if s >= len(text) {
			break
		}
		_, w := decodeRune(text[s:])
		s += w
	}
	return false, nil
}
