package rubyre

import "unicode/utf8"

type breakClass int

const (
	gcbOther breakClass = iota
	gcbCR
	gcbLF
	gcbControl
	gcbExtend
	gcbZWJ
	gcbRI
	gcbPrepend
	gcbSpacingMark
	gcbL
	gcbV
	gcbT
	gcbLV
	gcbLVT
)

type gcbTable struct {
	class breakClass
	has   func(rune) bool
}

var (
	gcbTables = func() []gcbTable {
		names := []struct {
			class breakClass
			prop  string
		}{
			{gcbCR, "graphemeclusterbreak=cr"}, {gcbLF, "graphemeclusterbreak=lf"},
			{gcbControl, "graphemeclusterbreak=control"}, {gcbExtend, "graphemeclusterbreak=extend"},
			{gcbZWJ, "graphemeclusterbreak=zwj"}, {gcbRI, "graphemeclusterbreak=regionalindicator"},
			{gcbPrepend, "graphemeclusterbreak=prepend"}, {gcbSpacingMark, "graphemeclusterbreak=spacingmark"},
			{gcbL, "graphemeclusterbreak=l"}, {gcbV, "graphemeclusterbreak=v"}, {gcbT, "graphemeclusterbreak=t"},
			{gcbLV, "graphemeclusterbreak=lv"}, {gcbLVT, "graphemeclusterbreak=lvt"},
		}
		var out []gcbTable
		for _, n := range names {
			out = append(out, gcbTable{n.class, builtinProperty(n.prop)})
		}
		return out
	}()
	extPict = builtinProperty("extendedpictographic")
)

// builtinProperty is a property the generated tables are known to hold.
func builtinProperty(name string) func(rune) bool {
	rs, ok := propertyRanges(name)
	if !ok {
		panic("rubyre: missing generated property " + name)
	}
	return inRanges(rs)
}

func classOf(r rune) breakClass {
	for _, t := range gcbTables {
		if t.has(r) {
			return t.class
		}
	}
	return gcbOther
}

// graphemeEnd returns the end of the extended grapheme cluster at pos (UAX #29).
func graphemeEnd(text string, pos int) int {
	r, w := utf8.DecodeRuneInString(text[pos:])
	prev := classOf(r)
	end := pos + w
	riCount := 0
	if prev == gcbRI {
		riCount = 1
	}
	pictSeq := extPict(r) // ExtPict Extend* so far
	zwjAfterPict := false
	for end < len(text) {
		nr, nw := utf8.DecodeRuneInString(text[end:])
		next := classOf(nr)
		brk := true
		switch {
		case prev == gcbCR && next == gcbLF:
			brk = false
		case prev == gcbControl || prev == gcbCR || prev == gcbLF:
		case next == gcbControl || next == gcbCR || next == gcbLF:
		case prev == gcbL && (next == gcbL || next == gcbV || next == gcbLV || next == gcbLVT):
			brk = false
		case (prev == gcbLV || prev == gcbV) && (next == gcbV || next == gcbT):
			brk = false
		case (prev == gcbLVT || prev == gcbT) && next == gcbT:
			brk = false
		case next == gcbExtend || next == gcbZWJ:
			brk = false
		case next == gcbSpacingMark:
			brk = false
		case prev == gcbPrepend:
			brk = false
		case zwjAfterPict && extPict(nr):
			brk = false
		case prev == gcbRI && next == gcbRI && riCount%2 == 1:
			brk = false
		}
		if brk {
			break
		}
		if next == gcbRI {
			riCount++
		} else {
			riCount = 0
		}
		switch {
		case extPict(nr):
			pictSeq, zwjAfterPict = true, false
		case next == gcbExtend && pictSeq:
			zwjAfterPict = false
		case next == gcbZWJ && pictSeq:
			zwjAfterPict = true
		default:
			pictSeq, zwjAfterPict = false, false
		}
		prev = next
		end += nw
	}
	return end
}
