// Package ui prints brew's Warning: and Error: lines (opoo and onoe).
package ui

import (
	"fmt"
	"io"
	"strings"

	"github.com/jigsmiths/brw/internal/sudo"
)

const (
	ansiRed    = "\x1b[31m"
	ansiYellow = "\x1b[33m"
	ansiReset  = "\x1b[0m"
)

func Warningf(w io.Writer, format string, args ...any) {
	label(w, "Warning:", ansiYellow, fmt.Sprintf(format, args...))
}

func Errorf(w io.Writer, format string, args ...any) {
	label(w, "Error:", ansiRed, fmt.Sprintf(format, args...))
}

func Error(w io.Writer, err error) { Errorf(w, "%s", err) }

func label(w io.Writer, name, color, msg string) {
	if w == nil {
		return
	}
	// A message that carries its own label is passed through, as brew's callers never double it.
	if !strings.HasPrefix(msg, name) {
		if sudo.ColorEnabled(w) {
			name = color + name + ansiReset
		}
		msg = name + " " + msg
	}
	if !strings.HasSuffix(msg, "\n") {
		msg += "\n"
	}
	_, _ = io.WriteString(w, msg)
}
