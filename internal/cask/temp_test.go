package cask

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jigsmiths/brw/internal/api"
)

func (ti *testInstall) tempEntries(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(ti.temp)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

const touchTemp = `{"type":"touch","path":{"base":"temp","path":"made"}}`

func TestInstallLeavesNoTempDirectoryBehind(t *testing.T) {
	ti := newTestInstall(t, appTarball)
	artifacts := `[{"app":["App.app"]},{"preflight_steps":[{"steps":[` + touchTemp + `]}]},
		{"postflight_steps":[{"steps":[{"type":"warn","message":"temp is {{temp}}"}]}]}]`
	if err := ti.in.Install(context.Background(), ti.cask(t, artifacts)); err != nil {
		t.Fatal(err)
	}
	if got := ti.tempEntries(t); len(got) != 0 {
		t.Errorf("HOMEBREW_TEMP holds %v", got)
	}
	if !strings.Contains(ti.warn.String(), "Warning: temp is "+ti.temp+"/cask-app-") {
		t.Errorf("{{temp}} was not the cask's directory:\n%s", ti.warn)
	}
}

func TestInstallThatNeverUsesTempMakesNoDirectory(t *testing.T) {
	ti := newTestInstall(t, appTarball)
	if err := ti.in.Install(context.Background(), ti.cask(t, appArtifacts)); err != nil {
		t.Fatal(err)
	}
	if got := ti.tempEntries(t); len(got) != 0 {
		t.Errorf("HOMEBREW_TEMP holds %v", got)
	}
}

func TestFailedInstallKeepsTheTempDirectoryAndSaysWhere(t *testing.T) {
	ti := newTestInstall(t, appTarball)
	artifacts := `[{"app":["App.app"]},{"postflight_steps":[{"steps":[` + touchTemp + `,{"type":"mkdir","path":{"base":"homebrew_prefix","path":"Caskroom"}}]}]}]`
	err := ti.in.Install(context.Background(), ti.cask(t, artifacts))
	if err == nil || !strings.HasPrefix(err.Error(), "File exists @ dir_s_mkdir - ") {
		t.Fatalf("err = %v", err)
	}
	got := ti.tempEntries(t)
	if len(got) != 1 || !strings.HasPrefix(got[0], "cask-app-") {
		t.Fatalf("HOMEBREW_TEMP holds %v", got)
	}
	kept := filepath.Join(ti.temp, got[0])
	if !exists(filepath.Join(kept, "made")) {
		t.Error("the files of the failed install were not kept")
	}
	if want := "Warning: Temporary files retained at:\n" + kept + "\n"; !strings.Contains(ti.warn.String(), want) {
		t.Errorf("warnings:\n%s\nwant %q", ti.warn, want)
	}
}

func TestPreflightAndPostflightShareTheTempDirectoryAndItsBackups(t *testing.T) {
	ti := newTestInstall(t, appTarball)
	artifacts := `[{"app":["App.app"]},{"preflight_steps":[{"steps":[
		{"type":"move","source":{"base":"staged_path","path":"tool"},"target":{"base":"temp","path":"backup/tool"}}]}]},
		{"postflight_steps":[{"steps":[
		{"type":"move","source":{"base":"temp","path":"backup/tool"},"target":{"base":"staged_path","path":"tool-restored"}}]}]}]`
	if err := ti.in.Install(context.Background(), ti.cask(t, artifacts)); err != nil {
		t.Fatal(err)
	}
	if !exists(filepath.Join(ti.prefix, "Caskroom/app/1.0/tool-restored")) || exists(filepath.Join(ti.prefix, "Caskroom/app/1.0/tool")) {
		t.Error("the backup was not moved back")
	}
}

func TestPostflightFailsWhenTheBackupItRestoresIsGone(t *testing.T) {
	ti := newTestInstall(t, appTarball)
	artifacts := `[{"app":["App.app"]},{"preflight_steps":[{"steps":[
		{"type":"move","source":{"base":"staged_path","path":"tool"},"target":{"base":"temp","path":"backup/tool"}},
		{"type":"remove","recursive":true,"paths":[{"base":"temp","path":"backup/tool"}]}]}]},
		{"postflight_steps":[{"steps":[
		{"type":"move","source":{"base":"temp","path":"backup/tool"},"target":{"base":"staged_path","path":"tool-restored"}}]}]}]`
	err := ti.in.Install(context.Background(), ti.cask(t, artifacts))
	if err == nil || !strings.HasPrefix(err.Error(), "Expected cask backup is missing:\n"+ti.temp+"/cask-app-") {
		t.Fatalf("err = %v", err)
	}
}

func TestUninstallHasItsOwnTempDirectoryAndRemovesIt(t *testing.T) {
	ti, _ := installed(t, `[{"app":["App.app"]},{"uninstall_postflight_steps":[{"steps":[`+touchTemp+`,{"type":"warn","message":"{{temp}}"}]}]}]`)
	ti.warn.Reset()
	if err := ti.in.Uninstall(context.Background(), "app", "1.0", false); err != nil {
		t.Fatal(err)
	}
	if got := ti.tempEntries(t); len(got) != 0 {
		t.Errorf("HOMEBREW_TEMP holds %v", got)
	}
	if !strings.Contains(ti.warn.String(), "Warning: "+ti.temp+"/cask-app-") {
		t.Errorf("warnings:\n%s", ti.warn)
	}
}

func TestFailedUninstallKeepsTheTempDirectory(t *testing.T) {
	ti, _ := installed(t, `[{"app":["App.app"]},{"uninstall_postflight_steps":[{"steps":[`+touchTemp+`,{"type":"mkdir","path":{"base":"homebrew_prefix","path":"Caskroom"}}]}]}]`)
	if err := ti.in.Uninstall(context.Background(), "app", "1.0", false); err == nil {
		t.Fatal("the uninstall steps should fail")
	}
	if got := ti.tempEntries(t); len(got) != 1 {
		t.Errorf("HOMEBREW_TEMP holds %v", got)
	}
	if !strings.Contains(ti.warn.String(), "Warning: Temporary files retained at:\n"+ti.temp+"/cask-app-") {
		t.Errorf("warnings:\n%s", ti.warn)
	}
}

func TestUpgradeSharesOneTempDirectoryBetweenTheOldAndTheNewCask(t *testing.T) {
	const handoff = `{"type":"write","content":"from the old cask","path":{"base":"temp","path":"handoff"}}`
	ti, _, c := upgradable(t, `[{"app":["App.app"]},{"uninstall_postflight_steps":[{"steps":[`+handoff+`]}]}]`)
	c.Artifacts = raws(t, `[{"app":["App.app"]},{"postflight_steps":[{"steps":[
		{"type":"copy","source":{"base":"temp","path":"handoff"},"target":{"base":"staged_path","path":"handoff"}}]}]}]`)
	if err := ti.in.Upgrade(context.Background(), installedCask(t, ti.prefix), c); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(ti.prefix, "Caskroom/app/2.0/handoff")); got != "from the old cask" {
		t.Errorf("handoff = %q", got)
	}
	if got := ti.tempEntries(t); len(got) != 0 {
		t.Errorf("HOMEBREW_TEMP holds %v", got)
	}
}

func TestFailedUpgradeKeepsTheTempDirectory(t *testing.T) {
	ti, _, c := upgradable(t, `[{"app":["App.app"]}]`)
	c.Artifacts = raws(t, `[{"preflight_steps":[{"steps":[`+touchTemp+`]}]},{"app":["Missing.app"]}]`)
	if err := ti.in.Upgrade(context.Background(), installedCask(t, ti.prefix), c); err == nil {
		t.Fatal("the upgrade should fail")
	}
	if got := ti.tempEntries(t); len(got) != 1 {
		t.Errorf("HOMEBREW_TEMP holds %v", got)
	}
	if !strings.Contains(ti.warn.String(), "Warning: Temporary files retained at:\n"+ti.temp+"/cask-app-") {
		t.Errorf("warnings:\n%s", ti.warn)
	}
}

func TestEachInstallOfADependencyHasItsOwnTempDirectory(t *testing.T) {
	ti := newTestInstall(t, appTarball)
	var inner string
	ti.in.SatisfyDependencies = func(ctx context.Context, _ api.Cask) error {
		dep := ti.cask(t, `[{"binary":["tool"]},{"postflight_steps":[{"steps":[`+touchTemp+`]}]}]`)
		dep.Token = "dep"
		inner = "ran"
		return ti.in.InstallAsDependency(ctx, dep)
	}
	artifacts := `[{"app":["App.app"]},{"postflight_steps":[{"steps":[` + touchTemp + `]}]}]`
	if err := ti.in.Install(context.Background(), ti.cask(t, artifacts)); err != nil {
		t.Fatal(err)
	}
	if inner != "ran" || len(ti.tempEntries(t)) != 0 {
		t.Errorf("dependency ran: %q, HOMEBREW_TEMP holds %v", inner, ti.tempEntries(t))
	}
}

func TestNameTokenIsTheListRubyPrints(t *testing.T) {
	ti := newTestInstall(t, appTarball)
	out := filepath.Join(ti.prefix, "name.txt")
	c := ti.cask(t, `[{"app":["App.app"]},{"postflight_steps":[{"steps":[{"type":"write","content":"{{name}} {{formula_name}}","path":{"path":"`+out+`"}}]}]}]`)
	c.Names = []string{`App "One"`, "Tw#{o}"}
	if err := ti.in.Install(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	want := `["App \"One\"", "Tw\#{o}"] ["App \"One\"", "Tw\#{o}"]`
	if got := readFile(t, out); got != want {
		t.Errorf("name = %q, want %q", got, want)
	}
}

func TestRubyStrings(t *testing.T) {
	for in, want := range map[string]string{"a": `"a"`, "é": `"é"`, "a\nb": `"a\nb"`, "\x01": `"\x01"`, "\x1b": `"\e"`, "#": `"#"`, "#$x": `"\#$x"`, "\xff": `"\xFF"`} {
		if got := rubyStrings([]string{in}); got != "["+want+"]" {
			t.Errorf("rubyStrings(%q) = %s, want [%s]", in, got, want)
		}
	}
	if got := rubyStrings(nil); got != "[]" {
		t.Errorf("rubyStrings(nil) = %s", got)
	}
}
