package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var helpCommandNames = []string{
	"list", "search", "deps", "uses", "outdated", "info", "install", "reinstall", "upgrade", "leaves",
	"uninstall", "autoremove", "link", "unlink", "cleanup", "pin", "unpin", "services", "version",
	"update", "trust", "untrust", "tap", "untap", "tag", "doctor",
}

func wantHelp(t *testing.T, cmd string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("help", cmd+".txt"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestHelpFlagPrintsTheCommandHelp(t *testing.T) {
	for _, cmd := range helpCommandNames {
		want := wantHelp(t, cmd)
		for _, flag := range []string{"-h", "--help"} {
			e := &env{host: linux}
			got, err := runCmd(t, e, cmd, flag)
			if err != nil || got != want || stderr(e) != "" {
				t.Errorf("%s %s = %q, %v, stderr %q; want the help text and no error", cmd, flag, got, err, stderr(e))
			}
		}
	}
}

func TestHelpFlagAfterOtherArguments(t *testing.T) {
	e := &env{host: linux}
	got, err := runCmd(t, e, "install", "--quiet", "-h")
	if err != nil || got != wantHelp(t, "install") {
		t.Errorf("install --quiet -h = %q, %v", got, err)
	}
}

func TestHelpCommandMatchesHelpFlag(t *testing.T) {
	for _, cmd := range helpCommandNames {
		e := &env{host: linux}
		got, err := runCmd(t, e, "help", cmd)
		if err != nil || got != wantHelp(t, cmd) || stderr(e) != "" {
			t.Errorf("help %s = %q, %v, stderr %q", cmd, got, err, stderr(e))
		}
	}
}

func TestHelpResolvesAliases(t *testing.T) {
	for alias, cmd := range map[string]string{"ls": "list", "rm": "uninstall", "remove": "uninstall", "abv": "info", "up": "update", "ln": "link"} {
		e := &env{host: linux}
		if got, err := runCmd(t, e, "help", alias); err != nil || got != wantHelp(t, cmd) {
			t.Errorf("help %s = %q, %v", alias, got, err)
		}
		e = &env{host: linux}
		if got, err := runCmd(t, e, alias, "-h"); err != nil || got != wantHelp(t, cmd) {
			t.Errorf("%s -h = %q, %v", alias, got, err)
		}
	}
}

func TestHelpForACommandWithASpec(t *testing.T) {
	e := &env{host: linux}
	got, err := runCmd(t, e, "help", "config")
	if err != nil || got != configSpec.help()+"\n" {
		t.Errorf("help config = %q, %v", got, err)
	}
}

func TestHelpOverviewStillPrintsUsage(t *testing.T) {
	for _, args := range [][]string{{"help"}, {"--help"}, {"-h"}} {
		e := &env{host: linux}
		got, err := runCmd(t, e, args[0])
		if err != nil || got != usage+"\n" {
			t.Errorf("%v = %q, %v", args, got, err)
		}
	}
}

func TestHelpForAnUnknownCommand(t *testing.T) {
	e := &env{host: linux}
	got, err := runCmd(t, e, "help", "nosuch")
	if got != "" {
		t.Errorf("stdout = %q, want none", got)
	}
	if err == nil || err.Error() != "Unknown command: brw nosuch" {
		t.Errorf("err = %v", err)
	}
}

func TestEveryHelpFileIsForACommand(t *testing.T) {
	files, err := filepath.Glob("help/*.txt")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".txt")
		found := false
		for _, c := range helpCommandNames {
			found = found || c == name
		}
		if !found {
			t.Errorf("%s has no entry in helpCommandNames", f)
		}
	}
	if len(files) != len(helpCommandNames) {
		t.Errorf("%d help files for %d commands", len(files), len(helpCommandNames))
	}
}
