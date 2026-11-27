package cask

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jigsmiths/brw/internal/poststep"
)

// lifecycle is what one install, upgrade or uninstall of a cask shares: brew's Cask#temp and what its steps expand {{name}} to.
// brw has no stored definition of an installed cask, so an uninstall has no names and expands {{name}} to the token.
type lifecycle struct {
	scratch *poststep.Scratch
	name    string
}

// withLifecycle runs op with a private temporary directory that goes away after, or stays and is named if op failed.
func (in *Installer) withLifecycle(token, name string, op func() error) (err error) {
	outer := in.life
	in.life = &lifecycle{scratch: poststep.NewScratch(in.tempParent(), token), name: name}
	defer func() {
		life := in.life
		in.life = outer
		kept, cerr := life.scratch.Cleanup(err != nil)
		if kept != "" {
			in.warnf("Temporary files retained at:\n%s", kept)
		}
		err = errors.Join(err, cerr)
	}()
	return op()
}

func (in *Installer) tempParent() string {
	return poststep.CurrentHost(in.Host.OS, in.Where.Home, in.Host.MacVersion).Temp
}

// rubyStrings is how Ruby prints a list of strings, which is what a cask's name expands to in a step.
func rubyStrings(list []string) string {
	quoted := make([]string, len(list))
	for i, s := range list {
		quoted[i] = rubyString(s)
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}

var rubyEscapes = map[rune]string{'"': `\"`, '\\': `\\`, '\n': `\n`, '\t': `\t`, '\r': `\r`, '\f': `\f`, '\v': `\v`, '\a': `\a`, '\b': `\b`, 0x1b: `\e`}

func rubyString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		next := s[i+size:]
		switch {
		case r == utf8.RuneError && size == 1:
			fmt.Fprintf(&b, `\x%02X`, s[i])
		case r == '#' && (strings.HasPrefix(next, "{") || strings.HasPrefix(next, "$") || strings.HasPrefix(next, "@")):
			b.WriteString(`\#`)
		case rubyEscapes[r] != "":
			b.WriteString(rubyEscapes[r])
		case r <= unicode.MaxASCII && !unicode.IsPrint(r):
			fmt.Fprintf(&b, `\x%02X`, r)
		case !unicode.IsPrint(r):
			fmt.Fprintf(&b, `\u{%X}`, r)
		default:
			b.WriteRune(r)
		}
		i += size
	}
	b.WriteByte('"')
	return b.String()
}
