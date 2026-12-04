package link

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLinkOverwriteReplacesAFileAndAnotherKegsLink(t *testing.T) {
	l, dir := newLinker(t)
	other := install(t, dir, "other", "2.0", files{"bin/tool", "lib/libo.dylib"})
	linkAll(t, l, dir, other)
	k := install(t, dir, "x", "1.0", files{"bin/a", "bin/tool", "lib/libo.dylib"})
	if err := os.WriteFile(filepath.Join(dir, "bin/a"), []byte("the user's"), 0o755); err != nil {
		t.Fatal(err)
	}
	l.Overwrite = true
	got := linkAll(t, l, dir, k)
	check(t, got, []string{
		"bin/a -> ../Cellar/x/1.0/bin/a",
		"bin/tool -> ../Cellar/x/1.0/bin/tool",
		"lib/libo.dylib -> ../Cellar/x/1.0/lib/libo.dylib",
		"opt/other -> ../Cellar/other/2.0",
		"opt/x -> ../Cellar/x/1.0",
		"var/homebrew/linked/other -> ../../../Cellar/other/2.0",
		"var/homebrew/linked/x -> ../../../Cellar/x/1.0",
	})
}

func TestLinkWithoutOverwriteStillRefuses(t *testing.T) {
	l, dir := newLinker(t)
	k := install(t, dir, "x", "1.0", files{"bin/a"})
	if err := os.WriteFile(filepath.Join(dir, "bin/a"), []byte("the user's"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := l.Link(k); err == nil {
		t.Fatal("want a conflict")
	}
}
