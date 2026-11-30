package poststep

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUpgradeSafeExecutableOutlivesASelfUpgrade(t *testing.T) {
	prefix, cache := t.TempDir(), t.TempDir()
	staged := filepath.Join(prefix, "Caskroom/brw/1.0")
	if err := os.MkdirAll(staged, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(staged, "brw"), []byte("brw 1.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(prefix, "bin/brw")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(staged, "brw"), link); err != nil {
		t.Fatal(err)
	}

	child := upgradeSafeExecutable(link, prefix, cache)

	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(staged, staged+".upgrading"); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(child)
	if err != nil {
		t.Fatalf("child executable gone after the upgrade moved brw: %v", err)
	}
	if string(got) != "brw 1.0" {
		t.Errorf("child executable = %q", got)
	}
	if fi, err := os.Stat(child); err != nil || fi.Mode()&0o111 == 0 {
		t.Errorf("child executable is not executable: %v %v", fi, err)
	}
}

func TestUpgradeSafeExecutableOutsideThePrefixIsItself(t *testing.T) {
	self := filepath.Join(t.TempDir(), "brw")
	if err := os.WriteFile(self, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := upgradeSafeExecutable(self, t.TempDir(), t.TempDir()); got != self {
		t.Errorf("upgradeSafeExecutable = %q, want %q", got, self)
	}
}
