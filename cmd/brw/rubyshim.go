package main

import (
	"errors"
	"strconv"
	"strings"
	"unicode"
)

// shellSplit is Ruby's Shellwords.shellsplit.
func shellSplit(line string) ([]string, error) {
	var words []string
	var field strings.Builder
	inField := false
	runes := []rune(line)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case unicode.IsSpace(r):
			if inField {
				words = append(words, field.String())
				field.Reset()
				inField = false
			}
		case r == '\'':
			end := indexRune(runes, i+1, '\'')
			if end < 0 {
				return nil, errors.New("Unmatched quote: " + rubyInspect(line)) //nolint:staticcheck // Ruby's message
			}
			field.WriteString(string(runes[i+1 : end]))
			i, inField = end, true
		case r == '"':
			j := i + 1
			for ; j < len(runes) && runes[j] != '"'; j++ {
				if runes[j] == '\\' && j+1 < len(runes) {
					if strings.ContainsRune("$`\"\\\n", runes[j+1]) {
						j++
					}
					field.WriteRune(runes[j])
					continue
				}
				field.WriteRune(runes[j])
			}
			if j >= len(runes) {
				return nil, errors.New("Unmatched quote: " + rubyInspect(line)) //nolint:staticcheck // Ruby's message
			}
			i, inField = j, true
		case r == '\\':
			if i+1 < len(runes) {
				i++
				field.WriteRune(runes[i])
			} else {
				field.WriteRune(r)
			}
			inField = true
		default:
			field.WriteRune(r)
			inField = true
		}
	}
	if inField {
		words = append(words, field.String())
	}
	return words, nil
}

func indexRune(runes []rune, from int, target rune) int {
	for i := from; i < len(runes); i++ {
		if runes[i] == target {
			return i
		}
	}
	return -1
}

// rubyInspectList is Array#inspect for strings.
func rubyInspectList(items []string) string {
	quoted := make([]string, len(items))
	for i, s := range items {
		quoted[i] = rubyInspect(s)
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}

// rubyInspect is String#inspect for the characters a shell word can hold.
func rubyInspect(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	runes := []rune(s)
	for i, r := range runes {
		switch {
		case r == '"' || r == '\\':
			b.WriteRune('\\')
			b.WriteRune(r)
		case r == '#' && i+1 < len(runes) && (runes[i+1] == '{' || runes[i+1] == '$' || runes[i+1] == '@'):
			b.WriteString(`\#`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\t':
			b.WriteString(`\t`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == 0x1b:
			b.WriteString(`\e`)
		case r < ' ' || r == 0x7f:
			b.WriteString(`\x` + strings.ToUpper(strconv.FormatInt(int64(r)+0x100, 16)[1:]))
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}
