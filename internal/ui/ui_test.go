package ui

import (
	"bytes"
	"errors"
	"testing"
)

func setColorEnv(t *testing.T, set map[string]string) {
	t.Helper()
	for _, k := range []string{"HOMEBREW_COLOR", "HOMEBREW_NO_COLOR", "NO_COLOR"} {
		t.Setenv(k, set[k])
	}
}

func TestPlain(t *testing.T) {
	setColorEnv(t, nil)
	for name, tc := range map[string]struct {
		call func(w *bytes.Buffer)
		want string
	}{
		"warning":          {func(w *bytes.Buffer) { Warningf(w, "%s is pinned", "jq") }, "Warning: jq is pinned\n"},
		"error":            {func(w *bytes.Buffer) { Errorf(w, "boom %d", 1) }, "Error: boom 1\n"},
		"error value":      {func(w *bytes.Buffer) { Error(w, errors.New("boom")) }, "Error: boom\n"},
		"multi line":       {func(w *bytes.Buffer) { Warningf(w, "a\nb") }, "Warning: a\nb\n"},
		"trailing newline": {func(w *bytes.Buffer) { Warningf(w, "a\n") }, "Warning: a\n"},
		"already prefixed": {func(w *bytes.Buffer) { Errorf(w, "Error: x") }, "Error: x\n"},
		"percent in arg":   {func(w *bytes.Buffer) { Warningf(w, "%s", "100%") }, "Warning: 100%\n"},
	} {
		t.Run(name, func(t *testing.T) {
			var w bytes.Buffer
			tc.call(&w)
			if w.String() != tc.want {
				t.Errorf("got %q, want %q", w.String(), tc.want)
			}
		})
	}
}

func TestColor(t *testing.T) {
	for name, tc := range map[string]struct {
		env  map[string]string
		want string
	}{
		"forced":   {map[string]string{"HOMEBREW_COLOR": "1"}, "\x1b[33mWarning:\x1b[0m x\n"},
		"no color": {map[string]string{"HOMEBREW_COLOR": "1", "HOMEBREW_NO_COLOR": "1"}, "Warning: x\n"},
		"NO_COLOR": {map[string]string{"HOMEBREW_COLOR": "1", "NO_COLOR": "1"}, "Warning: x\n"},
	} {
		t.Run(name, func(t *testing.T) {
			setColorEnv(t, tc.env)
			var w bytes.Buffer
			Warningf(&w, "x")
			if w.String() != tc.want {
				t.Errorf("got %q, want %q", w.String(), tc.want)
			}
		})
	}
	setColorEnv(t, map[string]string{"HOMEBREW_COLOR": "1"})
	var w bytes.Buffer
	Errorf(&w, "x")
	if want := "\x1b[31mError:\x1b[0m x\n"; w.String() != want {
		t.Errorf("got %q, want %q", w.String(), want)
	}
}
