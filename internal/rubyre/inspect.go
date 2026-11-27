package rubyre

import (
	"strings"
	"unicode"
)

const flagOrder = "mix"

var flagBits = map[byte]Options{'m': Multiline, 'i': IgnoreCase, 'x': Extended}

// exprStr is Ruby's rb_reg_expr_str: the source with slashes and unprintable ASCII escaped.
func exprStr(src string) string {
	var b strings.Builder
	rs := []rune(src)
	for i := 0; i < len(rs); i++ {
		c := rs[i]
		switch {
		case c == '\\' && i+1 < len(rs):
			b.WriteRune(c)
			i++
			b.WriteRune(rs[i])
		case c == '/':
			b.WriteString(`\/`)
		case unicode.IsPrint(c) || unicode.IsSpace(c):
			b.WriteRune(c)
		case c < asciiLimit:
			b.WriteString(`\x`)
			b.WriteString(strings.ToUpper(hexByteText(byte(c))))
		default:
			b.WriteRune(c)
		}
	}
	return b.String()
}

// Inspect is Regexp#inspect: the source between slashes followed by the m, i and x flags.
func Inspect(src string, opts Options) string {
	return "/" + exprStr(src) + "/" + Flags(opts)
}

func hexByteText(b byte) string {
	const digits = "0123456789abcdef"
	return string([]byte{digits[b>>4], digits[b&15]})
}

func Flags(opts Options) string {
	var b strings.Builder
	for i := range len(flagOrder) {
		if opts&flagBits[flagOrder[i]] != 0 {
			b.WriteByte(flagOrder[i])
		}
	}
	return b.String()
}

// ToS is Regexp#to_s: the source wrapped in a group that records which options are on and off.
func ToS(src string, opts Options) string {
	on := Flags(opts)
	var off strings.Builder
	for i := range len(flagOrder) {
		if opts&flagBits[flagOrder[i]] == 0 {
			off.WriteByte(flagOrder[i])
		}
	}
	if off.Len() == 0 {
		return "(?" + on + ":" + exprStr(src) + ")"
	}
	return "(?" + on + "-" + off.String() + ":" + exprStr(src) + ")"
}
