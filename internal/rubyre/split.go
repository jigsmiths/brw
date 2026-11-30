package rubyre

import "unicode/utf8"

// Split is String#split with a Regexp and no limit: captured groups join the fields, an empty match
// splits between characters and trailing empty fields are dropped.
func (re *Regexp) Split(text string) ([]string, error) {
	if !utf8.ValidString(text) {
		return nil, ErrInvalidUTF8
	}
	var fields []string
	beg, start := 0, 0
	lastEmpty := false
	for {
		m, err := re.find(text, start)
		if err != nil {
			return nil, err
		}
		if m == nil {
			break
		}
		whole := m.Spans[0]
		if start == whole.Start && whole.Start == whole.End {
			if text == "" {
				fields = append(fields, "")
				break
			}
			if !lastEmpty {
				if start == len(text) {
					start++
				} else {
					_, w := decodeRune(text[start:])
					start += w
				}
				lastEmpty = true
				continue
			}
			fields = append(fields, text[beg:start])
			beg = start
		} else {
			fields = append(fields, text[beg:whole.Start])
			beg, start = whole.End, whole.End
		}
		lastEmpty = false
		for _, g := range m.Spans[1:] {
			if g.Matched {
				fields = append(fields, text[g.Start:g.End])
			}
		}
	}
	if len(text) > beg {
		fields = append(fields, text[beg:])
	}
	for len(fields) > 0 && fields[len(fields)-1] == "" {
		fields = fields[:len(fields)-1]
	}
	return fields, nil
}
