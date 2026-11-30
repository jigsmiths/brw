package poststep

import (
	"fmt"
	"os"
	"strings"

	"github.com/jigsmiths/brw/internal/rubyre"
)

const regexpOptionMask = rubyre.IgnoreCase | rubyre.Extended | rubyre.Multiline

type inreplaceError map[string][]string

func (e inreplaceError) Error() string {
	var b strings.Builder
	b.WriteString("inreplace failed\n")
	for path, errs := range e {
		b.WriteString(path + ":\n")
		for _, m := range errs {
			b.WriteString("  " + m + "\n")
		}
	}
	return b.String()
}

func (r *runner) inreplace(s step) error {
	abs, err := r.target(s.Path)
	if err != nil {
		return err
	}
	before, after := r.expand(s.Before), r.expand(s.After)
	b, err := os.ReadFile(abs)
	if err != nil {
		return err
	}
	out, changed, shown, err := rubySubstitute(string(b), before, after, s)
	if err != nil {
		return err
	}
	if !changed && !s.SkipAudit {
		return inreplaceError{abs: {fmt.Sprintf("expected replacement of %s with %s", shown, rubyInspect(after))}}
	}
	mode := fileMode
	if fi, err := os.Stat(abs); err == nil {
		mode = fi.Mode().Perm()
	}
	if err := r.removeAny(abs); err != nil {
		return err
	}
	return r.writeFile(abs, []byte(out), mode)
}

// rubySubstitute is String#gsub! or #sub!, and shown is how the pattern reads in brew's audit message.
func rubySubstitute(text, before, after string, s step) (out string, changed bool, shown string, err error) {
	global := !s.FirstOnly
	if !s.Regexp {
		out, changed, err = rubyre.ReplaceString(text, before, after, global)
		return out, changed, rubyInspect(before), err
	}
	opts := rubyre.Options(s.RegexpOptions) & regexpOptionMask
	re, err := rubyre.Compile(before, opts)
	if err != nil {
		return "", false, "", err
	}
	out, changed, err = re.Replace(text, after, global)
	return out, changed, rubyre.Inspect(before, opts), err
}

func rubyInspect(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for i, r := range s {
		switch r {
		case '"', '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case '\n':
			b.WriteString(`\n`)
		case '\t':
			b.WriteString(`\t`)
		case '\r':
			b.WriteString(`\r`)
		case 0x1b:
			b.WriteString(`\e`)
		case '#':
			if i+1 < len(s) && strings.ContainsRune("{$@", rune(s[i+1])) {
				b.WriteByte('\\')
			}
			b.WriteByte('#')
		default:
			if r < 0x20 || r == 0x7f {
				fmt.Fprintf(&b, `\x%02X`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}
