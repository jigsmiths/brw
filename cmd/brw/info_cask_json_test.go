package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var brewCaskKeys = []string{
	"token", "full_token", "old_tokens", "tap", "name", "desc", "homepage", "url", "url_specs", "version",
	"autobump", "no_autobump_message", "skip_livecheck", "installed", "installed_time", "bundle_version",
	"bundle_short_version", "pinned", "pinned_version", "outdated", "sha256", "artifacts", "caveats",
	"caveats_rosetta", "depends_on", "conflicts_with", "container", "rename", "auto_updates", "deprecated",
	"deprecation_date", "deprecation_reason", "deprecation_replacement_formula", "deprecation_replacement_cask",
	"deprecate_args", "disabled", "disable_date", "disable_reason", "disable_replacement_formula",
	"disable_replacement_cask", "disable_args", "tap_git_head", "languages", "ruby_source_path",
	"ruby_source_checksum",
}

const caskStamp = "20261117083153.956"

type caskDoc struct {
	Formulae []map[string]any `json:"formulae"`
	Casks    []map[string]any `json:"casks"`
}

func objectKeys(t *testing.T, raw json.RawMessage) []string {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(raw))
	if _, err := dec.Token(); err != nil {
		t.Fatal(err)
	}
	var keys []string
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			t.Fatal(err)
		}
		keys = append(keys, tok.(string))
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			t.Fatal(err)
		}
	}
	return keys
}

func caskPrefix(t *testing.T) string {
	t.Helper()
	prefix := prefixWith(t, map[string]string{"jq@1.8.2": "jq"})
	linkKeg(t, prefix, "jq", "1.8.2")
	installCask(t, prefix, "slack", "4.53.292", "homebrew/cask")
	installCask(t, prefix, "1password-cli", "2.40.0", "homebrew/cask")
	writeFile(t, filepath.Join(prefix, "Caskroom/1password-cli/2.40.0/.keep"), "")
	pins := filepath.Join(prefix, "var/homebrew/pinned_casks")
	if err := os.MkdirAll(pins, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../../../Caskroom/1password-cli/2.40.0", filepath.Join(pins, "1password-cli")); err != nil {
		t.Fatal(err)
	}
	return prefix
}

func TestInfoJSONCasks(t *testing.T) {
	prefix := caskPrefix(t)
	e := &env{host: mac, client: apiServer(t)}
	run := func(args ...string) jsonRun {
		t.Helper()
		return runJSON(t, e, "info", append([]string{"-prefix", prefix}, args...)...)
	}

	got := run("--json=v2", "--cask", "slack", "1password-cli", "aptible")
	if got.status != 0 {
		t.Fatalf("status %d: %s", got.status, got.stderr)
	}
	var raw struct {
		Formulae []json.RawMessage `json:"formulae"`
		Casks    []json.RawMessage `json:"casks"`
	}
	decodeJSON(t, got.stdout, &raw)
	if len(raw.Formulae) != 0 || len(raw.Casks) != 3 {
		t.Fatalf("formulae %d, casks %d", len(raw.Formulae), len(raw.Casks))
	}
	for _, c := range raw.Casks {
		if keys := objectKeys(t, c); strings.Join(keys, " ") != strings.Join(brewCaskKeys, " ") {
			t.Errorf("keys = %v", keys)
		}
	}
	var doc caskDoc
	decodeJSON(t, got.stdout, &doc)

	stamp, err := time.ParseInLocation("20060102150405.000", caskStamp, time.Local)
	if err != nil {
		t.Fatal(err)
	}
	slack, op, aptible := doc.Casks[0], doc.Casks[1], doc.Casks[2]
	for k, want := range map[string]any{
		"token": "slack", "installed": "4.53.292", "installed_time": float64(stamp.Unix()),
		"pinned": false, "pinned_version": nil, "outdated": false,
	} {
		if slack[k] != want {
			t.Errorf("slack %s = %v, want %v", k, slack[k], want)
		}
	}
	for k, want := range map[string]any{
		"installed": "2.40.0", "outdated": true, "pinned": true, "pinned_version": "2.40.0",
	} {
		if op[k] != want {
			t.Errorf("1password-cli %s = %v, want %v", k, op[k], want)
		}
	}
	for k, want := range map[string]any{
		"installed": nil, "installed_time": nil, "bundle_version": nil, "bundle_short_version": nil,
		"outdated": false, "pinned": false,
	} {
		if aptible[k] != want {
			t.Errorf("aptible %s = %v, want %v", k, aptible[k], want)
		}
	}
	if arts := op["artifacts"]; !strings.Contains(toJSON(t, arts), prefix+"/bin/op") || strings.Contains(toJSON(t, arts), "$HOMEBREW_PREFIX") {
		t.Errorf("artifacts keep a placeholder: %.300s", toJSON(t, arts))
	}

	mixed := run("--json=v2", "jq", "slack")
	var md caskDoc
	decodeJSON(t, mixed.stdout, &md)
	if mixed.status != 0 || len(md.Formulae) != 1 || len(md.Casks) != 1 || md.Casks[0]["token"] != "slack" {
		t.Errorf("mixed = %.300s %s", mixed.stdout, mixed.stderr)
	}
	old := run("--json=v2", "--cask", "google-cloud-sdk")
	var od caskDoc
	decodeJSON(t, old.stdout, &od)
	if old.status != 0 || len(od.Casks) != 1 || od.Casks[0]["token"] != "gcloud-cli" {
		t.Errorf("old token = %.200s %s", old.stdout, old.stderr)
	}

	if v1 := run("--json=v1", "slack"); v1.status != 1 || v1.stdout != "" || !strings.Contains(v1.stderr, `No available formula with the name "slack".`) {
		t.Errorf("v1 slack = %+v", v1)
	}
	if bad := run("--json=v2", "--cask", "jq"); bad.status != 1 || bad.stdout != "" ||
		bad.stderr != "Error: Cask 'jq' is unavailable: No Cask with this name exists.\n" {
		t.Errorf("--cask jq = %+v", bad)
	}
}

func toJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestInfoJSONInstalledCasks(t *testing.T) {
	prefix := caskPrefix(t)
	e := &env{host: mac, client: apiServer(t)}
	run := func(args ...string) caskDoc {
		t.Helper()
		got := runJSON(t, e, "info", append([]string{"-prefix", prefix, "--json=v2", "--installed"}, args...)...)
		if got.status != 0 {
			t.Fatalf("%v: %d %s", args, got.status, got.stderr)
		}
		var doc caskDoc
		decodeJSON(t, got.stdout, &doc)
		return doc
	}
	tokens := func(doc caskDoc) []string {
		var out []string
		for _, c := range doc.Casks {
			out = append(out, c["token"].(string))
		}
		return out
	}

	both := run()
	if len(both.Formulae) != 1 || strings.Join(tokens(both), " ") != "1password-cli slack" {
		t.Errorf("both = %d formulae, casks %v", len(both.Formulae), tokens(both))
	}
	if only := run("--cask"); len(only.Formulae) != 0 || len(only.Casks) != 2 {
		t.Errorf("--cask = %d formulae, casks %v", len(only.Formulae), tokens(only))
	}
	if only := run("--formula"); len(only.Formulae) != 1 || len(only.Casks) != 0 {
		t.Errorf("--formula = %d formulae, casks %v", len(only.Formulae), tokens(only))
	}
}

func TestInfoJSONTapCask(t *testing.T) {
	t.Setenv("HOMEBREW_NO_REQUIRE_TAP_TRUST", "1")
	prefix := prefixWith(t, map[string]string{"jq@1.8.2": "jq"})
	src, err := os.ReadFile("../../internal/rb/testdata/tap/jigsmiths__tap__brw.rb")
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(prefix, "Library/Taps/jigsmiths/homebrew-tap/Casks/brw.rb"), string(src))
	installCask(t, prefix, "brw", "0.4.0", "jigsmiths/tap")
	e := &env{host: mac, client: apiServer(t)}

	got := runJSON(t, e, "info", "-prefix", prefix, "--json=v2", "--cask", "jigsmiths/tap/brw")
	if got.status != 0 {
		t.Fatalf("status %d: %s", got.status, got.stderr)
	}
	var raw struct{ Casks []json.RawMessage }
	decodeJSON(t, got.stdout, &raw)
	if len(raw.Casks) != 1 {
		t.Fatalf("casks = %.300s", got.stdout)
	}
	if keys := objectKeys(t, raw.Casks[0]); strings.Join(keys, " ") != strings.Join(brewCaskKeys, " ") {
		t.Errorf("keys = %v", keys)
	}
	var c map[string]any
	if err := json.Unmarshal(raw.Casks[0], &c); err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]any{
		"token": "brw", "full_token": "jigsmiths/tap/brw", "tap": "jigsmiths/tap", "autobump": true,
		"skip_livecheck": true, "no_autobump_message": nil, "installed": "0.4.0", "outdated": true,
		"ruby_source_path": "Casks/brw.rb",
	} {
		if c[k] != want {
			t.Errorf("%s = %v, want %v", k, c[k], want)
		}
	}
	if !strings.Contains(toJSON(t, c["artifacts"]), prefix+"/bin/brw") {
		t.Errorf("artifacts = %.300s", toJSON(t, c["artifacts"]))
	}
}
