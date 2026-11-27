package main

import (
	"errors"
	"strings"
	"testing"
)

func TestAliasesRunTheirCommand(t *testing.T) {
	prefix := prefixWith(t, map[string]string{"jq@1.8.2": "jq", "age@1.0": "age"})
	for _, alias := range []string{"ls"} {
		got, err := runCmd(t, &env{host: linux}, alias, "-prefix", prefix)
		if err != nil || got != "age\njq\n" {
			t.Errorf("%s = %q, %v", alias, got, err)
		}
	}
}

func TestAliasesToCommandsBrwLacksNameTheResolvedCommand(t *testing.T) {
	for alias, resolved := range map[string]string{
		"homepage": "home", "dr": "doctor", "post_install": "postinstall", "lc": "livecheck", "tc": "typecheck", "x": "exec",
	} {
		_, err := runCmd(t, &env{host: linux}, alias)
		var unknown unknownCommand
		if !errors.As(err, &unknown) || unknown.name != resolved {
			t.Errorf("%s: err = %v, want unknown command %q", alias, err, resolved)
		}
	}
}

func TestResolveAlias(t *testing.T) {
	for alias, want := range map[string]string{
		"ls": "list", "rm": "uninstall", "remove": "uninstall", "uninstal": "uninstall", "instal": "install",
		"abv": "info", "up": "update", "ln": "link", "-S": "search", "--repo": "--repository",
		"environment": "--env", "--config": "config", "-v": "--version", "list": "list", "foo": "foo",
	} {
		if got := resolveAlias(alias); got != want {
			t.Errorf("resolveAlias(%q) = %q, want %q", alias, got, want)
		}
	}
}

func reportOf(r reportedError) string {
	var b strings.Builder
	r.report(&b)
	return b.String()
}

func TestUnknownCommandReport(t *testing.T) {
	_, err := runCmd(t, &env{host: linux}, "instll")
	var r reportedError
	if !errors.As(err, &r) {
		t.Fatalf("err = %v, want a reportedError", err)
	}
	want := usage + "\n\nError: Invalid usage: Unknown command: brw instll\nDid you mean install or instal?\n"
	if got := reportOf(r); got != want {
		t.Errorf("report = %q, want %q", got, want)
	}
	_, err = runCmd(t, &env{host: linux}, "foo")
	if !errors.As(err, &r) || strings.Contains(reportOf(r), "Did you mean") {
		t.Errorf("foo: %v", err)
	}
}

func TestUnknownCommandWithAPathIsRejectedWithoutUsage(t *testing.T) {
	for _, cmd := range []string{"foo/bar", ".", ".."} {
		_, err := runCmd(t, &env{host: linux}, cmd)
		var r reportedError
		if !errors.As(err, &r) || reportOf(r) != "Error: Unknown command: brw "+cmd+"\n" {
			t.Errorf("%s: %v", cmd, err)
		}
	}
}
