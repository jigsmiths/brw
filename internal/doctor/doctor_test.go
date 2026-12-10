package doctor

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jigsmiths/brw/internal/cellar"
)

func mkdir(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
}

func symlink(t *testing.T, target, link string) {
	t.Helper()
	mkdir(t, filepath.Dir(link))
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	mkdir(t, filepath.Dir(path))
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeReceipt(t *testing.T, prefix, name, version, body string) {
	t.Helper()
	writeFile(t, filepath.Join(prefix, "Cellar", name, version, "INSTALL_RECEIPT.json"), body)
}

func writeCask(t *testing.T, prefix, token, receipt string) {
	t.Helper()
	writeFile(t, filepath.Join(prefix, "Caskroom", token, ".metadata", "INSTALL_RECEIPT.json"), receipt)
}

func anyFormula(name, tap string) (Formula, bool) {
	if tap != "" && tap != "homebrew/core" {
		name = tap + "/" + name
	}
	return Formula{FullName: name, Declared: func() []string { return nil }}, true
}

func envFor(t *testing.T, prefix string, lookup func(name, tap string) (Formula, bool)) Env {
	t.Helper()
	p := cellar.Prefix(prefix)
	kegs, err := p.Kegs()
	if err != nil {
		t.Fatal(err)
	}
	if lookup == nil {
		lookup = anyFormula
	}
	return Env{Prefix: p, Kegs: kegs, Formula: lookup}
}

func run(t *testing.T, name string, env Env) string {
	t.Helper()
	for _, c := range Checks() {
		if c.Name == name {
			return c.Run(env)
		}
	}
	t.Fatalf("no check named %s", name)
	return ""
}

const unlinkedHead = "You have unlinked kegs in your Cellar.\n" +
	"Leaving kegs unlinked can lead to build-trouble and cause formulae that depend on\n" +
	"those kegs to fail to run properly once built.\n\n" +
	"Run `brw link` on these:\n"

func TestUnlinkedKegs(t *testing.T) {
	prefix := t.TempDir()
	for _, n := range []string{"python@3.14", "jq", "openssl@3", "gone"} {
		writeReceipt(t, prefix, n, "1.0", `{}`)
	}
	symlink(t, "../../../Cellar/jq/1.0", filepath.Join(prefix, "var/homebrew/linked/jq"))
	lookup := func(n, tap string) (Formula, bool) {
		switch n {
		case "openssl@3":
			return Formula{FullName: n, KegOnlyHere: true}, true
		case "gone":
			return Formula{}, false
		}
		return Formula{FullName: n}, true
	}
	want := unlinkedHead + "  python@3.14\n"
	if got := run(t, "check_for_unlinked_but_not_keg_only", envFor(t, prefix, lookup)); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestUnlinkedKegsNoneWhenAllLinked(t *testing.T) {
	prefix := t.TempDir()
	writeReceipt(t, prefix, "jq", "1.0", `{}`)
	symlink(t, "../../../Cellar/jq/1.0", filepath.Join(prefix, "var/homebrew/linked/jq"))
	if got := run(t, "check_for_unlinked_but_not_keg_only", envFor(t, prefix, nil)); got != "" {
		t.Errorf("got %q, want no warning", got)
	}
}

func TestUnlinkedKegsAsksTheKegsOwnTap(t *testing.T) {
	prefix := t.TempDir()
	writeReceipt(t, prefix, "foo", "1.0", `{"source":{"tap":"user/tap"}}`)
	lookup := func(n, tap string) (Formula, bool) { return Formula{FullName: n, KegOnlyHere: tap == "user/tap"}, true }
	if got := run(t, "check_for_unlinked_but_not_keg_only", envFor(t, prefix, lookup)); got != "" {
		t.Errorf("got %q, want no warning for a keg-only tap formula", got)
	}
}

func TestUnlinkedKegsIgnoresRacksBrewIgnores(t *testing.T) {
	prefix := t.TempDir()
	writeReceipt(t, prefix, ".hidden", "1.0", `{}`)
	writeReceipt(t, prefix, "real", "1.0", `{}`)
	mkdir(t, filepath.Join(prefix, "Cellar/empty"))
	symlink(t, "real", filepath.Join(prefix, "Cellar/alias"))
	symlink(t, "../../../Cellar/real/1.0", filepath.Join(prefix, "var/homebrew/linked/real"))
	if got := run(t, "check_for_unlinked_but_not_keg_only", envFor(t, prefix, nil)); got != "" {
		t.Errorf("got %q, want no warning", got)
	}
}

const missingHead = "Some installed formulae or casks are missing dependencies:\n"

func TestMissingDeps(t *testing.T) {
	prefix := t.TempDir()
	writeReceipt(t, prefix, "gcloud-cli", "1.0", `{"runtime_dependencies":[{"full_name":"openssl@3"},{"full_name":"zlib"},{"full_name":"user/tap/libfoo"}]}`)
	writeReceipt(t, prefix, "zlib", "1.0", `{"runtime_dependencies":[]}`)
	mkdir(t, filepath.Join(prefix, "opt/libfoo"))
	want := missingHead + "  gcloud-cli: openssl@3\n\n" +
		"You should `brw install` the missing dependencies:\n  brw install --as-dependency openssl@3\n"
	if got := run(t, "check_missing_deps", envFor(t, prefix, nil)); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestMissingDepsOfCasks(t *testing.T) {
	prefix := t.TempDir()
	writeReceipt(t, prefix, "zlib", "1.0", `{"runtime_dependencies":[]}`)
	writeReceipt(t, prefix, "a", "1.0", `{"runtime_dependencies":[{"full_name":"gone"}]}`)
	writeCask(t, prefix, "tool", `{"runtime_dependencies":{"formula":[{"full_name":"zlib"},{"full_name":"openssl@3"}],"cask":[{"full_name":"othercask"},{"full_name":"here"}]}}`)
	writeCask(t, prefix, "plain", `{"time":1}`)
	mkdir(t, filepath.Join(prefix, "Caskroom/here"))
	mkdir(t, filepath.Join(prefix, "Caskroom/.hidden"))
	want := missingHead + "  a: gone\n  tool: openssl@3 othercask\n\n" +
		"You should `brw install` the missing dependencies:\n  brw install --as-dependency gone openssl@3 othercask\n"
	if got := run(t, "check_missing_deps", envFor(t, prefix, nil)); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestMissingDepsOfCasksSkipsLinksAndNamesTapsInFull(t *testing.T) {
	prefix := t.TempDir()
	writeCask(t, prefix, "real", `{"source":{"tap":"user/tap"},"runtime_dependencies":{"formula":[{"full_name":"gone"}]}}`)
	writeCask(t, prefix, "core", `{"source":{"tap":"homebrew/cask"},"runtime_dependencies":{"formula":[{"full_name":"gone2"}]}}`)
	symlink(t, "real", filepath.Join(prefix, "Caskroom/alias"))
	want := missingHead + "  core: gone2\n  user/tap/real: gone\n\n" +
		"You should `brw install` the missing dependencies:\n  brw install --as-dependency gone gone2\n"
	if got := run(t, "check_missing_deps", envFor(t, prefix, nil)); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestMissingDepsNoneWhenInstalled(t *testing.T) {
	prefix := t.TempDir()
	writeReceipt(t, prefix, "a", "1.0", `{"runtime_dependencies":[{"full_name":"b"}]}`)
	writeReceipt(t, prefix, "b", "1.0", `{"runtime_dependencies":[]}`)
	if got := run(t, "check_missing_deps", envFor(t, prefix, nil)); got != "" {
		t.Errorf("got %q, want no warning", got)
	}
}

func TestMissingDepsSkipsFormulaeBrewCannotLoad(t *testing.T) {
	prefix := t.TempDir()
	writeReceipt(t, prefix, "deleted", "1.0", `{"runtime_dependencies":[{"full_name":"gone"}]}`)
	lookup := func(string, string) (Formula, bool) { return Formula{}, false }
	if got := run(t, "check_missing_deps", envFor(t, prefix, lookup)); got != "" {
		t.Errorf("got %q, want no warning", got)
	}
}

func TestMissingDepsNamesTapFormulaeInFull(t *testing.T) {
	prefix := t.TempDir()
	writeReceipt(t, prefix, "foo", "1.0", `{"source":{"tap":"user/tap"},"runtime_dependencies":[{"full_name":"gone"}]}`)
	want := missingHead + "  user/tap/foo: gone\n\n" +
		"You should `brw install` the missing dependencies:\n  brw install --as-dependency gone\n"
	if got := run(t, "check_missing_deps", envFor(t, prefix, nil)); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestMissingDepsReadTheOptKeg(t *testing.T) {
	prefix := t.TempDir()
	writeReceipt(t, prefix, "a", "1.0", `{"runtime_dependencies":[{"full_name":"gone"}]}`)
	writeReceipt(t, prefix, "a", "2.0", `{"runtime_dependencies":[]}`)
	symlink(t, "../Cellar/a/1.0", filepath.Join(prefix, "opt/a"))
	if got := run(t, "check_missing_deps", envFor(t, prefix, nil)); got == "" {
		t.Error("got no warning, want the dependency of the opt keg reported")
	}
}

func TestMissingDepsFallBackToDeclaredDependencies(t *testing.T) {
	prefix := t.TempDir()
	writeReceipt(t, prefix, "old", "1.0", `{}`)
	writeReceipt(t, prefix, "recorded", "1.0", `{"runtime_dependencies":[]}`)
	lookup := func(n, tap string) (Formula, bool) {
		return Formula{FullName: n, Declared: func() []string { return []string{"gone"} }}, true
	}
	want := missingHead + "  old: gone\n\n" +
		"You should `brw install` the missing dependencies:\n  brw install --as-dependency gone\n"
	if got := run(t, "check_missing_deps", envFor(t, prefix, lookup)); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestBrokenSymlinks(t *testing.T) {
	prefix := t.TempDir()
	symlink(t, "../Cellar/gone/1.0/bin/gone", filepath.Join(prefix, "bin/gone"))
	writeFile(t, filepath.Join(prefix, "Cellar/ok/1.0/bin/ok"), "")
	symlink(t, "../Cellar/ok/1.0/bin/ok", filepath.Join(prefix, "bin/ok"))
	symlink(t, "nowhere", filepath.Join(prefix, "share/man/man1/stale.1"))
	symlink(t, "nowhere", filepath.Join(prefix, "other/stale"))
	want := "Broken symlinks were found:\n  " + filepath.Join(prefix, "bin/gone") + "\n  " +
		filepath.Join(prefix, "share/man/man1/stale.1") + "\n\nRemove them with `brw cleanup`\n"
	if got := run(t, "check_for_broken_symlinks", envFor(t, prefix, nil)); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestBrokenSymlinksDoNotFollowALinkedDirectory(t *testing.T) {
	prefix := t.TempDir()
	elsewhere := t.TempDir()
	symlink(t, "nowhere", filepath.Join(elsewhere, "stale"))
	symlink(t, elsewhere, filepath.Join(prefix, "lib"))
	if got := run(t, "check_for_broken_symlinks", envFor(t, prefix, nil)); got != "" {
		t.Errorf("got %q, want no warning", got)
	}
}

func TestBrokenSymlinksIncludeLibexecAndLinkRecords(t *testing.T) {
	prefix := t.TempDir()
	symlink(t, "nowhere", filepath.Join(prefix, "libexec/stale"))
	symlink(t, "../../../Cellar/gone/1.0", filepath.Join(prefix, "var/homebrew/linked/gone"))
	want := "Broken symlinks were found:\n  " + filepath.Join(prefix, "var/homebrew/linked/gone") + "\n  " +
		filepath.Join(prefix, "libexec/stale") + "\n\nRemove them with `brw cleanup`\n"
	if got := run(t, "check_for_broken_symlinks", envFor(t, prefix, nil)); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestUnreadableReceipt(t *testing.T) {
	prefix := t.TempDir()
	writeReceipt(t, prefix, "good", "1.0", `{}`)
	writeReceipt(t, prefix, "bad", "2.0", `{not json`)
	got := run(t, "check_for_unreadable_installed_formula", envFor(t, prefix, nil))
	const head = "Some installed formulae are not readable:\n  bad 2.0: "
	if len(got) <= len(head) || got[:len(head)] != head {
		t.Errorf("got %q, want it to start with %q", got, head)
	}
}

func TestChecksRunInBrewsOrder(t *testing.T) {
	var names []string
	for _, c := range Checks() {
		names = append(names, c.Name)
	}
	want := []string{
		"check_for_unlinked_but_not_keg_only",
		"check_for_unreadable_installed_formula",
		"check_for_broken_symlinks",
		"check_missing_deps",
	}
	if len(names) != len(want) {
		t.Fatalf("got %v, want %v", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("got %v, want %v", names, want)
		}
	}
}
