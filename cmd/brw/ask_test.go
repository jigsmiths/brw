package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestReadConfirmationTakesOneKeyPerAnswer(t *testing.T) {
	const invalid = "Invalid input. Please press 'y' to proceed, or 'n' to abort.\n"
	for _, tc := range []struct {
		keys, out string
		want      bool
	}{
		{"y", "", true},
		{"Y", "", true},
		{"n", "", false},
		{"\x1b", "", false},
		{"\x03", "", false},
		{"\x04", "", false},
		{"", "", false},
		{"xy", invalid, true},
		{"\r\nn", invalid + invalid, false},
	} {
		var out bytes.Buffer
		if got := readConfirmation(strings.NewReader(tc.keys), &out); got != tc.want || out.String() != tc.out {
			t.Errorf("%q: got %v and %q, want %v and %q", tc.keys, got, out.String(), tc.want, tc.out)
		}
	}
}
