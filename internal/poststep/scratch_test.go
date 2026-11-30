package poststep

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type caskFixture struct {
	*fixture
	scratch *Scratch
	apps    string
}

func newCaskFixture(t *testing.T) *caskFixture {
	t.Helper()
	f := newFixture(t)
	apps := t.TempDir()
	scratch := NewScratch(t.TempDir(), "tool")
	f.ctx = Context{Root: f.ctx.Root, Prefix: f.prefix, Token: "tool", Name: `["Tool"]`, Version: "2.0", Arch: "arm", OS: "darwin", User: "tester",
		Log: &f.log, Err: &f.log, Sandbox: Unsandboxed, Staged: filepath.Join(f.prefix, "Caskroom/tool/2.0"),
		AppDir: apps, Home: t.TempDir(), Temp: t.TempDir(), Scratch: scratch}
	return &caskFixture{fixture: f, scratch: scratch, apps: apps}
}

func (c *caskFixture) temp() string {
	c.t.Helper()
	dir, err := c.scratch.Dir()
	if err != nil {
		c.t.Fatal(err)
	}
	return dir
}

func (c *caskFixture) marker(path string) string {
	sum := sha256.Sum256([]byte(path))
	return filepath.Join(c.temp(), ".homebrew-backups", hex.EncodeToString(sum[:]))
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func TestScratchIsCreatedOnFirstUseAndRemovedOnCleanup(t *testing.T) {
	parent := t.TempDir()
	s := NewScratch(parent, "tool")
	if entries, _ := os.ReadDir(parent); len(entries) != 0 {
		t.Fatalf("the directory was made before it was used: %v", entries)
	}
	dir, err := s.Dir()
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := s.Dir(); again != dir {
		t.Errorf("the second call made another directory: %s and %s", dir, again)
	}
	if !strings.HasPrefix(filepath.Base(dir), "cask-tool-") || filepath.Dir(dir) != parent {
		t.Errorf("dir = %s", dir)
	}
	if fi, _ := os.Stat(dir); fi == nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("mode of %s = %v", dir, fi)
	}
	retained, err := s.Cleanup(false)
	if err != nil || retained != "" || exists(dir) {
		t.Errorf("Cleanup = %q, %v, still there: %v", retained, err, exists(dir))
	}
	next, _ := s.Dir()
	if next == dir {
		t.Error("a cleaned up scratch reused its directory")
	}
}

func TestScratchCleanupCanRetainTheFiles(t *testing.T) {
	s := NewScratch(t.TempDir(), "tool")
	dir, _ := s.Dir()
	retained, err := s.Cleanup(true)
	if err != nil || retained != dir || !exists(dir) {
		t.Errorf("Cleanup(true) = %q, %v, still there: %v", retained, err, exists(dir))
	}
	if retained, _ := NewScratch(t.TempDir(), "tool").Cleanup(true); retained != "" {
		t.Errorf("a scratch that was never used retained %q", retained)
	}
}

func TestTempBaseAndTokenAreTheCaskScratchDirectory(t *testing.T) {
	c := newCaskFixture(t)
	c.mustRun(`[{"type":"touch","path":{"base":"temp","path":"a"}},{"type":"touch","path":{"path":"{{temp}}/b"}}]`)
	for _, name := range []string{"a", "b"} {
		if !exists(filepath.Join(c.temp(), name)) {
			t.Errorf("%s is not in the scratch directory", name)
		}
	}
}

func TestMoveIntoTheScratchDirectoryLeavesABackupMarker(t *testing.T) {
	c := newCaskFixture(t)
	app := filepath.Join(c.apps, "Tool.app")
	if err := os.MkdirAll(app, 0o755); err != nil {
		t.Fatal(err)
	}
	c.mustRun(`[{"type":"move","source":{"path":"` + app + `"},"target":{"base":"temp","path":"backup/Tool.app"}}]`)
	backup := filepath.Join(c.temp(), "backup/Tool.app")
	if !exists(backup) || exists(app) {
		t.Fatal("the app was not moved")
	}
	if !exists(c.marker(backup)) {
		t.Error("no backup marker for the moved app")
	}
}

func TestMoveIntoAScratchDirectoryMarksTheNameInsideIt(t *testing.T) {
	c := newCaskFixture(t)
	app := filepath.Join(c.apps, "Tool.app")
	if err := os.MkdirAll(app, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(c.temp(), "backup"), 0o755); err != nil {
		t.Fatal(err)
	}
	c.mustRun(`[{"type":"move","source":{"path":"` + app + `"},"target":{"base":"temp","path":"backup"}}]`)
	if !exists(c.marker(filepath.Join(c.temp(), "backup/Tool.app"))) {
		t.Error("the marker is not for the path the app now has")
	}
}

func TestMoveOutOfTheScratchDirectoryRemovesTheMarker(t *testing.T) {
	c := newCaskFixture(t)
	app := filepath.Join(c.apps, "Tool.app")
	if err := os.MkdirAll(app, 0o755); err != nil {
		t.Fatal(err)
	}
	backup := filepath.Join(c.temp(), "Tool.app")
	c.mustRun(`[{"type":"move","source":{"path":"` + app + `"},"target":{"path":"` + backup + `"}}]`)
	c.mustRun(`[{"type":"move","source":{"path":"` + backup + `"},"target":{"path":"` + app + `"}}]`)
	if exists(c.marker(backup)) {
		t.Error("the marker outlived the backup it was for")
	}
	if !exists(app) {
		t.Error("the app did not come back")
	}
}

func TestMoveOfAMissingBackupFails(t *testing.T) {
	c := newCaskFixture(t)
	app := filepath.Join(c.apps, "Tool.app")
	if err := os.MkdirAll(app, 0o755); err != nil {
		t.Fatal(err)
	}
	backup := filepath.Join(c.temp(), "Tool.app")
	c.mustRun(`[{"type":"move","source":{"path":"` + app + `"},"target":{"path":"` + backup + `"}}]`)
	if err := os.RemoveAll(backup); err != nil {
		t.Fatal(err)
	}
	err := c.run(`[{"type":"move","source":{"path":"` + backup + `"},"target":{"path":"` + app + `"}}]`)
	if want := "Expected cask backup is missing:\n" + backup; err == nil || err.Error() != want {
		t.Errorf("err = %v, want %q", err, want)
	}
}

func TestBackupCheckRunsBeforeGuardsAndIsKeptForSymlinks(t *testing.T) {
	c := newCaskFixture(t)
	backup := filepath.Join(c.temp(), "Tool.app")
	if err := os.MkdirAll(filepath.Dir(c.marker(backup)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(c.marker(backup), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	step := `[{"type":"move","guards":[{"condition":"unless_exists","path":"/","id":"1"}],"source":{"path":"` + backup + `"},"target":{"path":"` + filepath.Join(c.apps, "Tool.app") + `"}}]`
	if err := c.run(step); err == nil || !strings.HasPrefix(err.Error(), "Expected cask backup is missing:") {
		t.Errorf("a guarded step skipped the check: %v", err)
	}
	if err := os.Symlink(filepath.Join(c.apps, "nowhere"), backup); err != nil {
		t.Fatal(err)
	}
	if err := c.run(step); err != nil {
		t.Errorf("a dangling symlink counts as a backup that is there: %v", err)
	}
}

func TestBackupMarkersAreOnlyForPathsInsideTheScratchDirectory(t *testing.T) {
	c := newCaskFixture(t)
	src := filepath.Join(c.apps, "a")
	if err := os.WriteFile(src, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	c.mustRun(`[{"type":"move","source":{"path":"` + src + `"},"target":{"path":"` + filepath.Join(c.apps, "b") + `"}}]`)
	if exists(filepath.Join(c.temp(), ".homebrew-backups")) {
		t.Error("a move outside the scratch directory made a marker")
	}
}

func TestFormulaStepsHaveNoBackupMarkers(t *testing.T) {
	f := newFixture(t)
	f.write("var/a", "x", 0o644)
	f.mustRun(`[{"type":"move","source":{"base":"var","path":"a"},"target":{"base":"temp","path":"a"}}]`)
	if exists(filepath.Join(f.ctx.Temp, ".homebrew-backups")) {
		t.Error("a formula step made a backup marker")
	}
	if !exists(filepath.Join(f.ctx.Temp, "a")) {
		t.Error("the formula's temp base is not Temp")
	}
}
