package poststep

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Messages are Ruby's, as the portable Ruby that brew ships prints them.

func (f *fixture) abs(rel string) string { return filepath.Join(f.prefix, rel) }

var formulaStepPrefix = regexp.MustCompile(`^post_install step \d+ \([a-z_]+\): `)

// specErr is what brew raises: the formula wrapper around it is brw's.
func (f *fixture) specErr(steps string) string {
	f.t.Helper()
	err := f.run(steps)
	if err == nil {
		f.t.Fatalf("%s did not fail", steps)
	}
	return formulaStepPrefix.ReplaceAllString(err.Error(), "")
}

func moveStep(source, target, extra string) string {
	return `[{"type":"move",` + extra + `"source":{"path":"` + source + `"},"target":{"path":"` + target + `"}}]`
}

func TestMoveIntoADirectoryTarget(t *testing.T) {
	f := newFixture(t)
	f.write("var/src.txt", "data", 0o644)
	f.mkdir("var/dir")
	f.mustRun(moveStep(f.abs("var/src.txt"), f.abs("var/dir"), ""))
	if f.read("var/dir/src.txt") != "data" || f.exists("var/src.txt") {
		t.Error("the source was not moved into the directory")
	}
}

func TestMoveOverwriteReplacesAnExistingDirectoryAtTheDestination(t *testing.T) {
	f := newFixture(t)
	f.write("var/App/new", "new", 0o644)
	f.write("var/target/App/old", "old", 0o644)
	f.mustRun(moveStep(f.abs("var/App"), f.abs("var/target"), `"overwrite":true,`))
	if !f.exists("var/target/App/new") || f.exists("var/target/App/old") {
		t.Error("the destination was merged instead of replaced")
	}
}

func TestMoveErrorsAreRubys(t *testing.T) {
	f := newFixture(t)
	f.write("var/a", "a", 0o644)
	f.write("var/b", "b", 0o644)
	f.mkdir("var/dir")
	f.write("var/dir/a", "x", 0o644)
	cases := []struct{ name, steps, want string }{
		{"missing source", moveStep(f.abs("var/nope"), f.abs("var/z"), `"overwrite":true,`),
			"No such file or directory @ rb_file_s_rename - (" + f.abs("var/nope") + ", " + f.abs("var/z") + ")"},
		{"no overwrite onto a directory", moveStep(f.abs("var/a"), f.abs("var/dir"), `"overwrite":false,`),
			"File exists - " + f.abs("var/dir/a")},
		{"same file", moveStep(f.abs("var/a"), f.abs("var/a"), ""),
			"same file: " + f.abs("var/a") + " and " + f.abs("var/a")},
		{"parent is a file", moveStep(f.abs("var/a"), f.abs("var/b/x"), `"overwrite":true,`),
			"File exists @ dir_s_mkdir - " + f.abs("var/b")},
	}
	for _, c := range cases {
		if got := f.specErr(c.steps); got != c.want {
			t.Errorf("%s: error = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestMoveForceSwallowsSystemErrorsOnlyWithoutAnOverwriteKey(t *testing.T) {
	f := newFixture(t)
	f.mustRun(moveStep(f.abs("var/nope"), f.abs("var/z"), `"force":true,`))
	if err := f.run(moveStep(f.abs("var/nope"), f.abs("var/z"), `"force":true,"overwrite":false,`)); err == nil {
		t.Error("with an overwrite key, force only means overwrite")
	}
}

func TestMoveSourceGlobMustMatchOneThing(t *testing.T) {
	f := newFixture(t)
	f.write("var/g/a1", "", 0o644)
	f.write("var/g/a2", "", 0o644)
	pattern := f.abs("var/g/a*")
	want := "install step source glob must match exactly one path: " + pattern
	if got := f.specErr(moveStep(pattern, f.abs("var/z"), `"source_glob":true,`)); got != want {
		t.Errorf("error = %q, want %q", got, want)
	}
	f.mustRun(moveStep(f.abs("var/g/a1*"), f.abs("var/z"), `"source_glob":true,"overwrite":true,`))
	if !f.exists("var/z") {
		t.Error("the one match was not moved")
	}
}

func TestMoveContentsUsesMvIntoTheTarget(t *testing.T) {
	f := newFixture(t)
	f.write("var/s/file", "new", 0o644)
	f.write("var/s/dir/x", "x", 0o644)
	f.write("var/t/file", "old", 0o644)
	f.mkdir("var/t/dir")
	step := `[{"type":"move_contents","source":{"path":"` + f.abs("var/s") + `"},"target":{"path":"` + f.abs("var/t") + `"}}]`
	if got, want := f.specErr(step), "File exists - "+f.abs("var/t/dir"); got != want {
		t.Errorf("error = %q, want %q (a directory is never replaced)", got, want)
	}
	missing := `[{"type":"move_children","source":{"path":"` + f.abs("var/none") + `"},"target":{"path":"` + f.abs("var/t") + `"}}]`
	if got, want := f.specErr(missing), "No such file or directory @ dir_initialize - "+f.abs("var/none"); got != want {
		t.Errorf("error = %q, want %q", got, want)
	}
}

func TestMoveContentsReplacesFiles(t *testing.T) {
	f := newFixture(t)
	f.write("var/s/file", "new", 0o644)
	f.write("var/t/file", "old", 0o644)
	f.mustRun(`[{"type":"move_contents","source":{"path":"` + f.abs("var/s") + `"},"target":{"path":"` + f.abs("var/t") + `"}}]`)
	if f.read("var/t/file") != "new" || f.exists("var/s/file") {
		t.Error("a file was not replaced")
	}
}

func copyStep(source, target, extra string) string {
	return `[{"type":"copy",` + extra + `"source":{"path":"` + source + `"},"target":{"path":"` + target + `"}}]`
}

func TestCopyKeepsTheModeOfAFileItOverwritesAndMasksANewOne(t *testing.T) {
	f := newFixture(t)
	f.write("var/src", "new", 0o777)
	f.write("var/old", "old", 0o600)
	f.mustRun(copyStep(f.abs("var/src"), f.abs("var/old"), ""))
	f.mustRun(copyStep(f.abs("var/src"), f.abs("var/fresh"), ""))
	mode := func(rel string) os.FileMode {
		fi, err := os.Stat(f.abs(rel))
		if err != nil {
			t.Fatal(err)
		}
		return fi.Mode().Perm()
	}
	if got := mode("var/old"); got != 0o600 || f.read("var/old") != "new" {
		t.Errorf("an overwritten file has mode %o and %q", got, f.read("var/old"))
	}
	if got, want := mode("var/fresh"), os.FileMode(0o777)&^processUmask; got != want {
		t.Errorf("a new file has mode %o, want %o", got, want)
	}
}

func TestCopyRecursiveMergesIntoAnExistingDirectory(t *testing.T) {
	f := newFixture(t)
	f.write("var/src/one", "1", 0o644)
	f.write("var/dest/src/keep", "k", 0o644)
	f.write("var/dest/src/one", "old", 0o644)
	f.mustRun(copyStep(f.abs("var/src"), f.abs("var/dest"), `"recursive":true,`))
	if f.read("var/dest/src/one") != "1" || f.read("var/dest/src/keep") != "k" {
		t.Error("cp_r with remove_destination replaces files and keeps the others")
	}
}

func TestCopyRecursiveFollowsASourceSymlinkAndKeepsInnerOnes(t *testing.T) {
	f := newFixture(t)
	f.write("var/real/x", "x", 0o644)
	if err := os.Symlink("x", f.abs("var/real/inner")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(f.abs("var/real"), f.abs("var/link")); err != nil {
		t.Fatal(err)
	}
	f.mustRun(copyStep(f.abs("var/link"), f.abs("var/copy"), `"recursive":true,`))
	if fi, _ := os.Lstat(f.abs("var/copy")); fi == nil || !fi.IsDir() {
		t.Fatal("the symlink at the root was not followed")
	}
	if f.link("var/copy/inner") != "x" {
		t.Error("a symlink inside the tree was not kept as it is")
	}
}

func TestCopyErrorsAreRubys(t *testing.T) {
	f := newFixture(t)
	f.write("var/a", "a", 0o644)
	f.write("var/b", "b", 0o644)
	f.mkdir("var/d")
	cases := []struct{ name, steps, want string }{
		{"exists without overwrite", copyStep(f.abs("var/a"), f.abs("var/b"), `"overwrite":false,`), "File exists - " + f.abs("var/b")},
		{"missing source", copyStep(f.abs("var/nope"), f.abs("var/z"), ""), "No such file or directory @ rb_sysopen - " + f.abs("var/nope")},
		{"missing source recursive", copyStep(f.abs("var/nope"), f.abs("var/z"), `"recursive":true,`),
			"No such file or directory @ rb_check_realpath_internal - " + f.abs("var/nope")},
		{"directory without recursive", copyStep(f.abs("var/d"), f.abs("var/z"), ""), "Is a directory - read"},
		{"same file", copyStep(f.abs("var/a"), f.abs("var/a"), ""), "same file: " + f.abs("var/a") + " and " + f.abs("var/a")},
	}
	for _, c := range cases {
		if got := f.specErr(c.steps); got != c.want {
			t.Errorf("%s: error = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestCopyOntoADanglingSymlinkCountsAsMissing(t *testing.T) {
	f := newFixture(t)
	f.write("var/a", "a", 0o644)
	if err := os.Symlink("nowhere", f.abs("var/dangling")); err != nil {
		t.Fatal(err)
	}
	f.mustRun(copyStep(f.abs("var/a"), f.abs("var/dangling"), `"overwrite":false,`))
}

func TestRemoveDoesNotExpandTheFilters(t *testing.T) {
	f := newFixture(t)
	f.write("var/file", "has {{token}} in it", 0o644)
	if err := os.Symlink("{{token}}", f.abs("var/link")); err != nil {
		t.Fatal(err)
	}
	f.mustRun(`[{"type":"remove","symlink_target_contains":"{{token}}","paths":[{"path":"` + f.abs("var/link") + `"}]},
		{"type":"remove","content_contains":"{{token}}","paths":[{"path":"` + f.abs("var/file") + `"}]}]`)
	if f.exists("var/link") || f.exists("var/file") {
		t.Error("a filter was expanded before it was compared")
	}
}

func TestRemoveNeverFailsWithoutSudo(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can remove anything")
	}
	f := newFixture(t)
	f.write("var/locked/file", "x", 0o644)
	if err := os.Chmod(f.abs("var/locked"), 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(f.abs("var/locked"), 0o755) })
	f.mustRun(`[{"type":"remove","paths":[{"path":"` + f.abs("var/locked/file") + `"}]},
		{"type":"remove","recursive":true,"paths":[{"path":"` + f.abs("var/locked") + `"}]}]`)
	if !f.exists("var/locked/file") {
		t.Error("the file was removed from a directory that cannot be written")
	}
}

func TestRemoveRecursiveDotStarEmptiesTheDirectory(t *testing.T) {
	f := newFixture(t)
	f.write("var/d/a", "", 0o644)
	f.write("var/d/.h", "", 0o644)
	f.write("var/d/sub/x", "", 0o644)
	f.mustRun(`[{"type":"remove","recursive":true,"paths":[{"path":"` + f.abs("var/d/.*") + `"}]}]`)
	if !f.exists("var/d") || f.exists("var/d/a") || f.exists("var/d/.h") || f.exists("var/d/sub") {
		t.Error("rm_rf of d/. removes what is in d and nothing else")
	}
}

func TestSymlinkSourceGlobWithoutWildcardsLinksAMissingSource(t *testing.T) {
	f := newFixture(t)
	f.mustRun(`[{"type":"symlink","source_glob":true,"source":{"path":"` + f.abs("var/missing") + `"},"target":{"path":"` + f.abs("var/link") + `"}}]`)
	if f.link("var/link") != f.abs("var/missing") {
		t.Errorf("link -> %q", f.link("var/link"))
	}
}

func TestSymlinkExistsErrorIsRubys(t *testing.T) {
	f := newFixture(t)
	f.write("var/there", "x", 0o644)
	step := `[{"type":"symlink","source":{"path":"/a"},"target":{"path":"` + f.abs("var/there") + `"}}]`
	if got, want := f.specErr(step), "File exists @ syserr_fail2_in - "+f.abs("var/there"); got != want {
		t.Errorf("error = %q, want %q", got, want)
	}
}

func TestMkdirAndMkdirPErrorsAreRubys(t *testing.T) {
	f := newFixture(t)
	f.write("var/file", "x", 0o644)
	f.mkdir("var/dir")
	cases := []struct{ name, steps, want string }{
		{"mkdir exists", `[{"type":"mkdir","path":{"path":"` + f.abs("var/dir") + `"}}]`, "File exists @ dir_s_mkdir - " + f.abs("var/dir")},
		{"mkdir without parent", `[{"type":"mkdir","path":{"path":"` + f.abs("var/no/dir") + `"}}]`, "No such file or directory @ dir_s_mkdir - " + f.abs("var/no/dir")},
		{"mkdir_p through a file", `[{"type":"mkdir_p","path":{"path":"` + f.abs("var/file/x/y") + `"}}]`, "File exists @ dir_s_mkdir - " + f.abs("var/file")},
	}
	for _, c := range cases {
		if got := f.specErr(c.steps); got != c.want {
			t.Errorf("%s: error = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestMkdirModeFollowsTheUmask(t *testing.T) {
	f := newFixture(t)
	f.mustRun(`[{"type":"mkdir_p","path":{"path":"` + f.abs("var/a/b") + `"}}]`)
	fi, err := os.Stat(f.abs("var/a/b"))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := fi.Mode().Perm(), os.FileMode(0o777)&^processUmask; got != want {
		t.Errorf("mode = %o, want %o", got, want)
	}
}

func TestTouchCreatesTheTargetOfADanglingSymlink(t *testing.T) {
	f := newFixture(t)
	f.mkdir("var")
	if err := os.Symlink(f.abs("var/target"), f.abs("var/link")); err != nil {
		t.Fatal(err)
	}
	f.mustRun(`[{"type":"touch","path":{"path":"` + f.abs("var/link") + `"}}]`)
	if !f.exists("var/target") {
		t.Error("touch followed no symlink")
	}
}

func TestLinkChildrenMissingSourceErrorIsRubys(t *testing.T) {
	f := newFixture(t)
	step := `[{"type":"link_children","source":{"path":"` + f.abs("var/none") + `"},"target":{"path":"` + f.abs("var/t") + `"}}]`
	if got, want := f.specErr(step), "No such file or directory @ dir_initialize - "+f.abs("var/none"); got != want {
		t.Errorf("error = %q, want %q", got, want)
	}
}

func TestLinkDirMissingSourceErrorIsRubys(t *testing.T) {
	f := newFixture(t)
	step := `[{"type":"link_dir","source":{"path":"` + f.abs("var/none") + `"},"target":{"path":"` + f.abs("var/t") + `"}}]`
	if got, want := f.specErr(step), "No such file or directory - "+f.abs("var/none"); got != want {
		t.Errorf("error = %q, want %q", got, want)
	}
}

func TestLinkChildrenReplacesLinksAndLinksIntoADirectoryThatIsInTheWay(t *testing.T) {
	f := newFixture(t)
	f.write("var/s/a", "a", 0o644)
	f.write("var/s/b", "b", 0o644)
	f.mkdir("var/t/b")
	f.mustRun(`[{"type":"link_children","prefix":"p-","source":{"path":"` + f.abs("var/s") + `"},"target":{"path":"` + f.abs("var/t") + `"}}]`)
	f.mustRun(`[{"type":"link_children","source":{"path":"` + f.abs("var/s") + `"},"target":{"path":"` + f.abs("var/t") + `"}}]`)
	if f.link("var/t/a") != "../s/a" || f.link("var/t/p-a") != "../s/a" {
		t.Errorf("links: %q and %q", f.link("var/t/a"), f.link("var/t/p-a"))
	}
	if f.link("var/t/b/b") != "../s/b" {
		t.Errorf("a link was not made inside the directory that is in the way: %v", f.exists("var/t/b/b"))
	}
}

func TestWriteNeedsContentAndKeepsTheModeOfAFile(t *testing.T) {
	f := newFixture(t)
	f.write("var/conf", "old", 0o600)
	step := `[{"type":"write","overwrite":true,"path":{"path":"` + f.abs("var/conf") + `"}}]`
	if got, want := f.specErr(step), "install step write requires content"; got != want {
		t.Errorf("error = %q, want %q", got, want)
	}
	f.mustRun(`[{"type":"write","overwrite":true,"content":"new {{HOMEBREW_PREFIX}}","path":{"path":"` + f.abs("var/conf") + `"}}]`)
	fi, err := os.Stat(f.abs("var/conf"))
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 || f.read("var/conf") != "new "+f.prefix {
		t.Errorf("mode %o, content %q", fi.Mode().Perm(), f.read("var/conf"))
	}
	entries, _ := os.ReadDir(f.abs("var"))
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".conf") {
			t.Errorf("the temporary file %s was left", e.Name())
		}
	}
}

func TestWriteChecksExistenceThroughSymlinks(t *testing.T) {
	f := newFixture(t)
	f.mkdir("var")
	if err := os.Symlink(f.abs("var/real"), f.abs("var/link")); err != nil {
		t.Fatal(err)
	}
	f.mustRun(`[{"type":"write","content":"x","path":{"path":"` + f.abs("var/link") + `"}}]`)
	if !f.exists("var/link") {
		t.Error("a dangling symlink counts as a file that is there")
	}
	if fi, err := os.Lstat(f.abs("var/link")); err != nil || fi.Mode().IsRegular() == false {
		t.Errorf("the link was not replaced by a file: %v", err)
	}
}
