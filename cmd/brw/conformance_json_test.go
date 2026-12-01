package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	osexec "os/exec"
	"slices"
	"strings"
	"testing"
)

func brewRun(t *testing.T, args ...string) jsonRun {
	t.Helper()
	cmd := osexec.Command("brew", args...)
	cmd.Env = append(os.Environ(), "HOMEBREW_NO_AUTO_UPDATE=1", "HOMEBREW_NO_ENV_HINTS=1")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	status := 0
	if exit, ok := errors.AsType[*osexec.ExitError](err); ok {
		status = exit.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return jsonRun{stdout.String(), stderr.String(), status}
}

func brwRun(t *testing.T, e *env, cmd string, args ...string) jsonRun {
	t.Helper()
	return runJSON(t, e, cmd, args...)
}

func brwNames(s string) string {
	return strings.NewReplacer("Homebrew", "brw", "brew", "brw").Replace(s)
}

func compareFormulaEntries(t *testing.T, want, got []map[string]json.RawMessage) {
	t.Helper()
	if len(want) != len(got) {
		t.Fatalf("brew listed %d formulae, brw %d", len(want), len(got))
	}
	compact := func(raw json.RawMessage) string {
		var b bytes.Buffer
		if err := json.Compact(&b, raw); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	for i, w := range want {
		g := got[i]
		var name string
		_ = json.Unmarshal(w["name"], &name)
		for k := range w {
			if slices.Contains(apiSourceKeys, k) {
				continue
			}
			if g[k] == nil {
				t.Errorf("%s: brw has no %q", name, k)
			} else if compact(w[k]) != compact(g[k]) {
				t.Errorf("%s: %q differs\nbrw:  %.200s\nbrew: %.200s", name, k, g[k], w[k])
			}
		}
		for k := range g {
			if w[k] == nil {
				t.Errorf("%s: brw has an extra key %q", name, k)
			}
		}
	}
}

func TestConformanceInfoJSONVersions(t *testing.T) {
	e := conformanceEnv(t)
	names := infoNames(t, e)

	for _, flag := range []string{"--json", "--json=v1"} {
		want := brewRun(t, append([]string{"info", flag, "--formula"}, names...)...)
		got := brwRun(t, e, "info", append([]string{flag, "--formula"}, names...)...)
		if want.status != 0 || got.status != 0 {
			t.Fatalf("%s: brew %d %.200s, brw %d %.200s", flag, want.status, want.stderr, got.status, got.stderr)
		}
		var w, g []map[string]json.RawMessage
		decodeJSON(t, want.stdout, &w)
		decodeJSON(t, got.stdout, &g)
		compareFormulaEntries(t, w, g)
	}

	type doc struct {
		Formulae []map[string]json.RawMessage `json:"formulae"`
	}
	want := brewRun(t, append([]string{"info", "--installed", "--json=v1"}, names...)...)
	got := brwRun(t, e, "info", append([]string{"--installed", "--json=v1"}, names...)...)
	var w, g []map[string]json.RawMessage
	decodeJSON(t, want.stdout, &w)
	decodeJSON(t, got.stdout, &g)
	compareFormulaEntries(t, w, g)

	wantV2 := brewRun(t, "info", "--installed", "--json=v2", "--formula")
	gotV2 := brwRun(t, e, "info", "--installed", "--json=v2", "--formula")
	var wd, gd doc
	decodeJSON(t, wantV2.stdout, &wd)
	decodeJSON(t, gotV2.stdout, &gd)
	compareFormulaEntries(t, wd.Formulae, gd.Formulae)
}

func TestConformanceJSONErrors(t *testing.T) {
	e := conformanceEnv(t)
	names := installedNames(t, e)
	if len(names) == 0 {
		t.Skip("needs an installed formula")
	}
	f := names[0]
	cases := [][]string{
		{"info", "--json=v3", f}, {"info", "--json=", f}, {"info", "--json=V2", f},
		{"info", "--json=v2", "nosuch"}, {"info", "--json=v1", "nosuch"}, {"info", "--json", "nosuch"},
		{"info", "--json=v1", "--cask", "nosuch"}, {"info", "--json=v2", "--cask", "nosuch"},
		{"info", "--json=v1", "slack"}, {"info", "--json=v2", "--cask", f}, {"info", "--json=v2", "--cask", "slack", "nosuch"},
		{"info", "--json", "v2", f},
		{"info", "--json=v1", "--json=v2", f},
		{"outdated", "--json=v1"}, {"outdated", "--json=v3"}, {"outdated", "--json="}, {"outdated", "--json=V2"},
		{"outdated", "--json=v2", "--json=v1"},
	}
	for _, args := range cases {
		want := brewRun(t, args...)
		got := brwRun(t, e, args[0], args[1:]...)
		if want.status != got.status || want.stdout != got.stdout || brwNames(want.stderr) != brwNames(got.stderr) {
			t.Errorf("%v differs\nbrw:  %d %.300q %.600q\nbrew: %d %.300q %.600q", args,
				got.status, got.stdout, got.stderr, want.status, want.stdout, want.stderr)
		}
	}
}

func TestConformanceOutdatedJSON(t *testing.T) {
	e := conformanceEnv(t)
	for _, args := range [][]string{{"--json"}, {"--json=v2"}, {"--json=v2", "--formula"}} {
		want := brewRun(t, append([]string{"outdated"}, args...)...)
		got := brwRun(t, e, "outdated", args...)
		var w, g map[string]any
		decodeJSON(t, want.stdout, &w)
		decodeJSON(t, got.stdout, &g)
		if !jsonEqual(w, g) {
			t.Errorf("outdated %v differs\nbrw:\n%s\nbrew:\n%s", args, got.stdout, want.stdout)
		}
	}
}

func jsonEqual(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return bytes.Equal(x, y)
}

// caskSourceKeys are left out: brew reads them from its internal API, brw from the cask API.
var caskSourceKeys = []string{"tap_git_head"}

// compareArtifacts ignores the order of artifacts of one kind, which brew
// shuffles with an unstable sort that brw cannot replay from the sorted API.
// Tap casks may lack artifacts brew finds by globbing the Caskroom, so brw's
// list need only be contained in brew's.
func compareArtifacts(t *testing.T, token string, want, got json.RawMessage) {
	t.Helper()
	var w, g []json.RawMessage
	_ = json.Unmarshal(want, &w)
	_ = json.Unmarshal(got, &g)
	asStrings := func(list []json.RawMessage) []string {
		var out []string
		for _, raw := range list {
			var v any
			_ = json.Unmarshal(raw, &v)
			b, _ := json.Marshal(v)
			out = append(out, string(b))
		}
		slices.Sort(out)
		return out
	}
	ws, gs := asStrings(w), asStrings(g)
	if strings.Contains(token, "/") {
		for _, a := range gs {
			if !slices.Contains(ws, a) {
				t.Errorf("%s: brw has an artifact brew lacks: %.300s", token, a)
			}
		}
		return
	}
	if !slices.Equal(ws, gs) {
		t.Errorf("%s: artifacts differ\nbrw:  %.600s\nbrew: %.600s", token, got, want)
	}
}

type caskDocRaw struct {
	Formulae []map[string]json.RawMessage `json:"formulae"`
	Casks    []map[string]json.RawMessage `json:"casks"`
}

func TestConformanceInfoJSONCasks(t *testing.T) {
	e := conformanceEnv(t)
	for _, args := range [][]string{
		{"--json=v2", "--installed"},
		{"--json=v2", "--installed", "--cask"},
		{"--json=v2", "--installed", "--formula"},
	} {
		want := brewRun(t, append([]string{"info"}, args...)...)
		got := brwRun(t, e, "info", args...)
		if want.status != 0 || got.status != 0 {
			t.Fatalf("%v: brew %d %.200s, brw %d %.200s", args, want.status, want.stderr, got.status, got.stderr)
		}
		var w, g caskDocRaw
		decodeJSON(t, want.stdout, &w)
		decodeJSON(t, got.stdout, &g)
		compareCaskEntries(t, w.Casks, g.Casks)
	}

	for _, names := range [][]string{{"--cask", "docker", "nosuch"}, {"--cask", "act"}, {"act", "nosuch"}} {
		args := append([]string{"--json=v2"}, names...)
		want := brewRun(t, append([]string{"info"}, args...)...)
		got := brwRun(t, e, "info", args...)
		if want.status != got.status || want.stdout != got.stdout || brwNames(want.stderr) != brwNames(got.stderr) {
			t.Errorf("%v differs\nbrw:  %d %.300q %.600q\nbrew: %d %.300q %.600q", args,
				got.status, got.stdout, got.stderr, want.status, want.stdout, want.stderr)
		}
	}
}

func TestConformanceInfoJSONMixed(t *testing.T) {
	e := conformanceEnv(t)
	for _, names := range [][]string{{"act", "1password"}, {"1password", "act"}, {"--cask", "docker", "slack"}, {"--cask", "1password@nightly"}} {
		args := append([]string{"--json=v2"}, names...)
		want := brewRun(t, append([]string{"info"}, args...)...)
		got := brwRun(t, e, "info", args...)
		if want.status != 0 || got.status != 0 {
			t.Fatalf("%v: brew %d %.200s, brw %d %.200s", args, want.status, want.stderr, got.status, got.stderr)
		}
		var w, g caskDocRaw
		decodeJSON(t, want.stdout, &w)
		decodeJSON(t, got.stdout, &g)
		compareFormulaEntries(t, w.Formulae, g.Formulae)
		compareCaskEntries(t, w.Casks, g.Casks)
	}
}

func compareCaskEntries(t *testing.T, want, got []map[string]json.RawMessage) {
	t.Helper()
	if len(want) != len(got) {
		t.Fatalf("brew listed %d casks, brw %d", len(want), len(got))
	}
	for i, w := range want {
		g := got[i]
		var token string
		_ = json.Unmarshal(w["full_token"], &token)
		for k := range w {
			if slices.Contains(caskSourceKeys, k) {
				continue
			}
			if k == "artifacts" {
				compareArtifacts(t, token, w[k], g[k])
				continue
			}
			var a, b any
			_ = json.Unmarshal(w[k], &a)
			_ = json.Unmarshal(g[k], &b)
			if g[k] == nil {
				t.Errorf("%s: brw has no %q", token, k)
			} else if !jsonEqual(a, b) {
				t.Errorf("%s: %q differs\nbrw:  %.300s\nbrew: %.300s", token, k, g[k], w[k])
			}
		}
		for k := range g {
			if w[k] == nil {
				t.Errorf("%s: brw has an extra key %q", token, k)
			}
		}
	}
}
