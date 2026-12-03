package main

import (
	"testing"
)

func TestMissingArgumentsPrintHelpAndUsageError(t *testing.T) {
	for _, tt := range []struct{ cmd, thing string }{
		{"search", "text or regex"},
		{"uses", "formula"},
		{"pin", "installed formula or installed cask"},
		{"unpin", "installed formula or installed cask"},
		{"link", "installed formula or installed cask"},
		{"unlink", "installed formula or installed cask"},
		{"uninstall", "installed formula or installed cask"},
		{"reinstall", "formula or cask"},
		{"install", "formula or cask"},
		{"untap", "tap"},
	} {
		t.Run(tt.cmd, func(t *testing.T) {
			e := &env{host: mac}
			got := runJSON(t, e, tt.cmd)
			help, _ := helpFor(tt.cmd)
			want := help + "\nError: Invalid usage: This command requires at least 1 " + tt.thing + " argument.\n"
			if got.stderr != want || got.status != 1 || got.stdout != "" {
				t.Errorf("status %d stdout %q\nstderr %q\nwant   %q", got.status, got.stdout, got.stderr, want)
			}
		})
	}
}

func TestUnknownOptionPrintsHelpThenError(t *testing.T) {
	for _, cmd := range []string{
		"upgrade", "leaves", "outdated", "list", "info", "deps", "cleanup", "search", "tap",
		"install", "uninstall", "reinstall", "link", "unlink", "pin", "unpin", "uses", "untap", "autoremove", "update",
	} {
		t.Run(cmd, func(t *testing.T) {
			e := &env{host: mac}
			got := runJSON(t, e, cmd, "--bogus")
			help, _ := helpFor(cmd)
			want := help + "Error: invalid option: --bogus\n"
			if got.stderr != want || got.status != 1 || got.stdout != "" {
				t.Errorf("status %d stdout %q\nstderr %q\nwant   %q", got.status, got.stdout, got.stderr, want)
			}
		})
	}
}

func TestOtherOptionErrorsStayBare(t *testing.T) {
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"--f"}, "Error: ambiguous option: --f\n"},
		{[]string{"--formula=x"}, "Error: needless argument: --formula=x\n"},
	} {
		got := runJSON(t, &env{host: mac}, "list", tt.args...)
		if got.stderr != tt.want || got.status != 1 {
			t.Errorf("list %v: status %d stderr %q, want %q", tt.args, got.status, got.stderr, tt.want)
		}
	}
	got := runJSON(t, &env{host: mac}, "install", "--appdir")
	if got.stderr != "Error: missing argument: --appdir\n" || got.status != 1 {
		t.Errorf("install --appdir: status %d stderr %q", got.status, got.stderr)
	}
}
