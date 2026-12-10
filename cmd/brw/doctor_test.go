package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jigsmiths/brw/internal/api"
)

const wantDoctorHeader = "Please note that these warnings are just used to help the brw maintainers\n" +
	"with debugging if you file an issue. If everything you use brw for is\n" +
	"working fine: please don't worry or file an issue; just ignore this. Thanks!\n"

func doctorPrefix(t *testing.T, linked ...string) string {
	t.Helper()
	prefix := t.TempDir()
	for _, name := range []string{"jq", "openssl@3"} {
		writeFile(t, filepath.Join(prefix, "Cellar", name, "1.0", "INSTALL_RECEIPT.json"), `{"runtime_dependencies":[]}`)
	}
	for _, name := range linked {
		if err := os.MkdirAll(filepath.Join(prefix, "var/homebrew/linked"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("../../../Cellar/"+name+"/1.0", filepath.Join(prefix, "var/homebrew/linked", name)); err != nil {
			t.Fatal(err)
		}
	}
	return prefix
}

func runDoctor(t *testing.T, prefix string, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	return runDoctorWith(t, &env{host: mac, client: apiServer(t)}, prefix, args...)
}

func runDoctorWith(t *testing.T, e *env, prefix string, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	e.err = &bytes.Buffer{}
	out, err := runCmd(t, e, "doctor", append([]string{"-prefix", prefix}, args...)...)
	return out, e.err.(*bytes.Buffer).String(), err
}

func writeKeg(t *testing.T, prefix, name, receipt string) {
	t.Helper()
	writeFile(t, filepath.Join(prefix, "Cellar", name, "1.0", "INSTALL_RECEIPT.json"), receipt)
}

func TestDoctorKegOnlyReasonsFollowTheHost(t *testing.T) {
	prefix := t.TempDir()
	writeKeg(t, prefix, "sqlite", `{"runtime_dependencies":[]}`)
	if _, stderr, err := runDoctorWith(t, &env{host: mac, client: apiServer(t)}, prefix, "check_for_unlinked_but_not_keg_only"); err != nil {
		t.Errorf("macOS: err = %v, stderr %q, want sqlite left alone as keg-only", err, stderr)
	}
	_, stderr, err := runDoctorWith(t, &env{host: linux, client: apiServer(t)}, prefix, "check_for_unlinked_but_not_keg_only")
	if err == nil || !strings.Contains(stderr, "Run `brw link` on these:\n  sqlite\n") {
		t.Errorf("linux: err = %v, stderr %q, want sqlite reported unlinked", err, stderr)
	}
}

func TestDoctorSkipsFormulaeNotInTheListing(t *testing.T) {
	prefix := t.TempDir()
	writeKeg(t, prefix, "ghost", `{"runtime_dependencies":[{"full_name":"gone"}]}`)
	out, stderr, err := runDoctor(t, prefix)
	if err != nil || out != "Your system is ready to brew.\n" {
		t.Errorf("doctor = %q, %q, %v, want ghost left alone", out, stderr, err)
	}
}

func TestDoctorFallsBackToDeclaredDependencies(t *testing.T) {
	prefix := t.TempDir()
	writeKeg(t, prefix, "sqlite", `{}`)
	_, stderr, err := runDoctor(t, prefix, "check_missing_deps")
	if err == nil || !strings.Contains(stderr, "  sqlite: readline\n") {
		t.Errorf("err = %v, stderr %q, want sqlite's declared readline reported", err, stderr)
	}
}

func TestDoctorSaysWhenTheListingIsUnavailable(t *testing.T) {
	e := &env{host: mac, client: &api.Client{URL: "http://127.0.0.1:1", CaskURL: "http://127.0.0.1:1", CacheDir: t.TempDir()}}
	out, stderr, err := runDoctorWith(t, e, doctorPrefix(t))
	if err != nil {
		t.Fatalf("err = %v, want the checks that need the listing skipped, not failed", err)
	}
	for _, name := range []string{"check_for_unlinked_but_not_keg_only", "check_missing_deps"} {
		if !strings.Contains(stderr, "Skipped "+name+": ") {
			t.Errorf("stderr = %q, want %s reported as skipped", stderr, name)
		}
	}
	if out != "" {
		t.Errorf("stdout = %q, want no all-clear when checks were skipped", out)
	}
}

func TestDoctorCleanPrefix(t *testing.T) {
	out, stderr, err := runDoctor(t, doctorPrefix(t, "jq"))
	if err != nil || out != "Your system is ready to brew.\n" {
		t.Errorf("doctor = %q, %v, want the ready line", out, err)
	}
	if !strings.Contains(stderr, "Skipped") {
		t.Errorf("stderr = %q, want it to say checks were skipped", stderr)
	}
}

func TestDoctorWarnsLikeBrew(t *testing.T) {
	out, stderr, err := runDoctor(t, doctorPrefix(t))
	var buf bytes.Buffer
	if got := exitStatus(&buf, err); got != 1 || buf.Len() != 0 {
		t.Errorf("exit = %d with %q, want 1 and nothing printed", got, buf.String())
	}
	if out != "\n" {
		t.Errorf("stdout = %q, want a blank line like brew", out)
	}
	want := wantDoctorHeader + "\nWarning: You have unlinked kegs in your Cellar.\n"
	if !strings.HasPrefix(stderr, want) || !strings.Contains(stderr, "Run `brw link` on these:\n  jq\n") ||
		strings.Contains(stderr, "openssl@3\n") {
		t.Errorf("stderr = %q, want %q, then jq alone (openssl@3 is keg-only)", stderr, want)
	}
}

func TestDoctorQuiet(t *testing.T) {
	out, stderr, err := runDoctor(t, doctorPrefix(t), "-q")
	if err == nil || out != "" {
		t.Errorf("doctor -q = %q, %v, want no stdout and a failure", out, err)
	}
	if strings.Contains(stderr, "Please note") || !strings.Contains(stderr, "Warning: You have unlinked kegs") {
		t.Errorf("stderr = %q, want the warning without the header", stderr)
	}
}

func TestDoctorNamedChecks(t *testing.T) {
	out, stderr, err := runDoctor(t, doctorPrefix(t), "check_missing_deps")
	if err != nil || out != "Your system is ready to brew.\n" || strings.Contains(stderr, "Skipped") {
		t.Errorf("doctor check_missing_deps = %q, %q, %v, want only that check, passing", out, stderr, err)
	}
	_, _, err = runDoctor(t, doctorPrefix(t), "check_nope")
	if err == nil || err.Error() != "No check available by the name: check_nope" {
		t.Errorf("err = %v, want brew's message", err)
	}
}

func TestDoctorListChecks(t *testing.T) {
	out, _, err := runDoctor(t, doctorPrefix(t), "--list-checks")
	want := "check_for_broken_symlinks\ncheck_for_unlinked_but_not_keg_only\ncheck_for_unreadable_installed_formula\ncheck_missing_deps\n"
	if err != nil || out != want {
		t.Errorf("--list-checks = %q, %v, want %q", out, err, want)
	}
}
