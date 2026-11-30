package poststep

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

func TestSandboxDirectoryIsCompactAndPrivate(t *testing.T) {
	parent := t.TempDir()
	dir, err := newSandboxDir(parent, filepath.Join(parent, "bin/brew"), func(m string) { t.Errorf("warned: %s", m) })
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^s-[A-Za-z0-9]{8}$`).MatchString(filepath.Base(dir)) || filepath.Dir(dir) != parent {
		t.Errorf("dir = %s, want %s/s-XXXXXXXX", dir, parent)
	}
	if fi, err := os.Stat(dir); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("mode = %v, %v", fi.Mode(), err)
	}
}

func TestSandboxDirectoryNamesDiffer(t *testing.T) {
	parent := t.TempDir()
	seen := map[string]bool{}
	for range 20 {
		dir, err := newSandboxDir(parent, "", func(string) {})
		if err != nil {
			t.Fatal(err)
		}
		if seen[dir] {
			t.Fatalf("%s was handed out twice", dir)
		}
		seen[dir] = true
	}
}

func TestRemovingASandboxDirectoryGetsPastReadOnlyDirectories(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads anything")
	}
	dir := t.TempDir()
	locked := filepath.Join(dir, "a", "locked")
	if err := os.MkdirAll(locked, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(locked, "file"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0o500); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(dir, "a"), 0o500); err != nil {
		t.Fatal(err)
	}
	chmodRemoveAll(dir)
	if _, err := os.Lstat(dir); err == nil {
		t.Error("the directory is still there")
	}
}

func TestRemovingASandboxDirectoryDoesNotFollowSymlinks(t *testing.T) {
	outside := t.TempDir()
	keep := filepath.Join(outside, "keep")
	if err := os.WriteFile(keep, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	chmodRemoveAll(dir)
	if _, err := os.Stat(keep); err != nil {
		t.Errorf("a symlink was followed out of the directory: %v", err)
	}
}
