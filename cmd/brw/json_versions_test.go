package main

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

type jsonRun struct {
	stdout, stderr string
	status         int
}

func runJSON(t *testing.T, e *env, cmd string, args ...string) jsonRun {
	t.Helper()
	e.err = &bytes.Buffer{}
	out, err := runCmd(t, e, cmd, args...)
	var report bytes.Buffer
	status := exitStatus(&report, err)
	return jsonRun{out, e.err.(*bytes.Buffer).String() + report.String(), status}
}

func decodeJSON(t *testing.T, s string, v any) {
	t.Helper()
	if err := json.Unmarshal([]byte(s), v); err != nil {
		t.Fatalf("not JSON: %v\n%.300s", err, s)
	}
}

func TestInfoJSONVersions(t *testing.T) {
	prefix := prefixWith(t, map[string]string{"jq@1.8.2": "jq", "age@1.0": "age"})
	linkKeg(t, prefix, "jq", "1.8.2")
	e := &env{host: linux, client: apiServer(t)}
	run := func(args ...string) jsonRun {
		t.Helper()
		return runJSON(t, e, "info", append([]string{"-prefix", prefix}, args...)...)
	}

	bare, v1, v2 := run("--json", "jq"), run("--json=v1", "jq"), run("--json=v2", "jq")
	if bare.status != 0 || v1.status != 0 || v2.status != 0 {
		t.Fatalf("statuses %d %d %d: %s %s %s", bare.status, v1.status, v2.status, bare.stderr, v1.stderr, v2.stderr)
	}
	if bare.stdout != v1.stdout {
		t.Errorf("bare --json is not v1:\n%.200s", bare.stdout)
	}
	var list []map[string]any
	decodeJSON(t, v1.stdout, &list)
	var doc struct {
		Formulae []map[string]any `json:"formulae"`
		Casks    []any            `json:"casks"`
	}
	decodeJSON(t, v2.stdout, &doc)
	if len(list) != 1 || len(doc.Formulae) != 1 || len(doc.Casks) != 0 || !reflect.DeepEqual(list[0], doc.Formulae[0]) {
		t.Errorf("v1 and v2 entries differ: %.200s vs %.200s", v1.stdout, v2.stdout)
	}

	if got := run("--json=v1", "--json=v2", "jq"); got.stdout != v2.stdout {
		t.Errorf("the last --json wins, got %.100s", got.stdout)
	}
	if got := run("--json", "v2", "jq"); got.status != 1 || !strings.Contains(got.stderr, `No available formula with the name "v2".`) {
		t.Errorf("--json does not take the next argument: %+v", got)
	}
}

func TestInfoJSONInstalled(t *testing.T) {
	prefix := prefixWith(t, map[string]string{"jq@1.8.2": "jq", "xz@5.8.1": "jq"})
	e := &env{host: linux, client: apiServer(t)}
	got := runJSON(t, e, "info", "-prefix", prefix, "--json=v1", "--installed", "--formula")
	var list []struct{ Name string }
	decodeJSON(t, got.stdout, &list)
	if got.status != 0 || len(list) != 2 || list[0].Name != "jq" || list[1].Name != "xz" {
		t.Errorf("info --json=v1 --installed = %+v", got)
	}
	got = runJSON(t, e, "info", "-prefix", prefix, "--json=v2", "--installed")
	if got.status != 0 || !strings.HasPrefix(got.stdout, "{\n  \"formulae\": [") {
		t.Errorf("info --json=v2 --installed = %+v", got)
	}
}

func TestInfoJSONInstalledCasksNotSupported(t *testing.T) {
	prefix := prefixWith(t, map[string]string{"jq@1.8.2": "jq"})
	installCask(t, prefix, "slack", "4.53.292", "homebrew/cask")
	e := &env{host: mac, client: apiServer(t)}
	got := runJSON(t, e, "info", "-prefix", prefix, "--json=v2", "--installed")
	if got.status != 1 || got.stdout != "" || !strings.Contains(got.stderr, "not supported yet") {
		t.Errorf("= %+v", got)
	}
	if got := runJSON(t, e, "info", "-prefix", prefix, "--json=v2", "--cask", "slack"); got.status != 1 || got.stdout != "" || !strings.Contains(got.stderr, "not supported yet") {
		t.Errorf("--cask = %+v", got)
	}
}

func TestInfoJSONErrors(t *testing.T) {
	prefix := prefixWith(t, map[string]string{"jq@1.8.2": "jq"})
	e := &env{host: linux, client: apiServer(t)}
	run := func(args ...string) jsonRun {
		t.Helper()
		return runJSON(t, e, "info", append([]string{"-prefix", prefix}, args...)...)
	}

	for _, v := range []string{"v3", "", "V2"} {
		want := wantHelp(t, "info") + "\nError: Invalid usage: invalid JSON version: " + v + "\n"
		if got := run("--json="+v, "jq"); got.stdout != "" || got.stderr != want || got.status != 1 {
			t.Errorf("--json=%s = %+v, want stderr %q", v, got, want)
		}
	}
	want := wantHelp(t, "info") + "\nError: Invalid usage: Cannot specify `--cask` when using `--json=v1`!\n"
	if got := run("--json=v1", "--cask", "jq"); got.stdout != "" || got.stderr != want || got.status != 1 {
		t.Errorf("v1 --cask = %+v", got)
	}
	for _, args := range [][]string{{"--json=v2", "nosuchformula"}, {"--json=v1", "nosuchformula"}, {"--json", "nosuchformula"}} {
		got := run(args...)
		if got.stdout != "" || got.status != 1 || !strings.HasPrefix(got.stderr, "Error: No available formula with the name \"nosuchformula\".") {
			t.Errorf("%v = %+v", args, got)
		}
	}
	if got := run("--json=v2", "--cask", "nosuchcask"); got.stderr != "Error: Cask 'nosuchcask' is unavailable: No Cask with this name exists.\n" || got.status != 1 {
		t.Errorf("v2 --cask nosuch = %+v", got)
	}
	if got := run("--installed", "jq"); got.status != 1 || !strings.Contains(got.stderr, "not supported yet") {
		t.Errorf("--installed without --json = %+v", got)
	}
}

func TestOutdatedJSONVersions(t *testing.T) {
	prefix := prefixWith(t, map[string]string{"jq@1.0": "jq"})
	e := &env{host: linux, client: apiServer(t)}
	run := func(args ...string) jsonRun {
		t.Helper()
		return runJSON(t, e, "outdated", append([]string{"-prefix", prefix}, args...)...)
	}

	bare, v2 := run("--json"), run("--json=v2")
	if bare.status != 0 || bare.stdout != v2.stdout || !strings.HasPrefix(bare.stdout, "{\n  \"formulae\": [") {
		t.Errorf("bare = %+v, v2 = %+v", bare, v2)
	}
	if got := run("--json=v1"); got.stdout != "" || got.status != 1 ||
		got.stderr != "Error: `brw outdated --json=v1` is no longer supported. Use brw outdated --json=v2 instead.\n" {
		t.Errorf("v1 = %+v", got)
	}
	for _, v := range []string{"v3", "", "V2"} {
		want := wantHelp(t, "outdated") + "\nError: Invalid usage: invalid JSON version: " + v + "\n"
		if got := run("--json=" + v); got.stdout != "" || got.stderr != want || got.status != 1 {
			t.Errorf("--json=%s = %+v", v, got)
		}
	}
	if got := run("--json=v2", "--json=v1"); got.status != 1 {
		t.Errorf("the last --json wins: %+v", got)
	}
}
