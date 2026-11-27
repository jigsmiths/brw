package relocate

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"

	"github.com/jigsmiths/brw/internal/fsx"
	"github.com/jigsmiths/brw/internal/machoedit"
)

var le = binary.LittleEndian

func pad8(n int) int { return (n + 7) &^ 7 }

func dylib(cmd uint32, name string) []byte {
	b := make([]byte, pad8(24+len(name)+1))
	le.PutUint32(b[0:], cmd)
	le.PutUint32(b[4:], uint32(len(b)))
	le.PutUint32(b[8:], 24)
	copy(b[24:], name)
	return b
}

func rpath(path string) []byte {
	b := make([]byte, pad8(12+len(path)+1))
	le.PutUint32(b[0:], 0x8000001c)
	le.PutUint32(b[4:], uint32(len(b)))
	le.PutUint32(b[8:], 12)
	copy(b[12:], path)
	return b
}

// macho builds a thin arm64 file with room for longer names after its commands.
func macho(fileType uint32, cmds ...[]byte) string {
	data := make([]byte, 0x1000)
	le.PutUint32(data[0:], 0xfeedfacf)
	le.PutUint32(data[4:], 0x0100000c) // arm64
	le.PutUint32(data[12:], fileType)
	le.PutUint32(data[16:], uint32(len(cmds)))
	off := 32
	for _, c := range cmds {
		copy(data[off:], c)
		off += len(c)
	}
	le.PutUint32(data[20:], uint32(off-32))
	return string(data)
}

const (
	typeExecute = 2
	typeDylib   = 6
	cmdLoad     = 0xc
	cmdID       = 0xd
)

func TestMachORelocatesNamesLikeBrew(t *testing.T) {
	lib := macho(typeDylib,
		dylib(cmdID, "@@HOMEBREW_PREFIX@@/opt/jq/lib/libjq.1.dylib"),
		dylib(cmdLoad, "@@HOMEBREW_CELLAR@@/jq/1.0/lib/libother.dylib"),
		dylib(cmdLoad, "@@HOMEBREW_PREFIX@@/opt/oniguruma/lib/libonig.5.dylib"),
		dylib(cmdLoad, "/usr/lib/libSystem.B.dylib"),
		dylib(cmdLoad, "@rpath/libkept.dylib"),
		dylib(cmdLoad, "@loader_path/libkept2.dylib"),
		dylib(cmdLoad, "@executable_path/libkept3.dylib"),
		rpath("@@HOMEBREW_PREFIX@@/lib"),
		rpath("@loader_path/../lib"),
	)
	exe := macho(typeExecute, dylib(cmdLoad, "@@HOMEBREW_CELLAR@@/jq/1.0/lib/libjq.1.dylib"))
	untouched := macho(typeExecute, dylib(cmdLoad, "/usr/lib/libSystem.B.dylib"))
	r, dir := stage(t, map[string]string{"lib/libjq.1.dylib": lib, "bin/jq": exe, "bin/plain": untouched})

	modified, err := MachO(r, keg, []string{"lib/libjq.1.dylib", "bin/jq", "bin/plain"}, loc)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"lib/libjq.1.dylib", "bin/jq"}; !reflect.DeepEqual(modified, want) {
		t.Errorf("modified = %v, want %v (a file with nothing to change is left out)", modified, want)
	}

	f, err := machoedit.Parse("libjq.1.dylib", []byte(read(t, dir, "lib/libjq.1.dylib")))
	if err != nil {
		t.Fatal(err)
	}
	if id, _ := f.DylibID(); id != "/opt/brw/opt/jq/lib/libjq.1.dylib" {
		t.Errorf("id = %q", id)
	}
	wantLibs := []string{
		"/opt/brw/Cellar/jq/1.0/lib/libother.dylib", "/opt/brw/opt/oniguruma/lib/libonig.5.dylib", "/usr/lib/libSystem.B.dylib",
		"@rpath/libkept.dylib", "@loader_path/libkept2.dylib", "@executable_path/libkept3.dylib",
	}
	if got := f.Dylibs(); !reflect.DeepEqual(got, wantLibs) {
		t.Errorf("dylibs = %v\nwant     %v", got, wantLibs)
	}
	if got := f.Rpaths(); !reflect.DeepEqual(got, []string{"/opt/brw/lib", "@loader_path/../lib"}) {
		t.Errorf("rpaths = %v", got)
	}
	if read(t, dir, "bin/plain") != untouched {
		t.Error("a file with nothing to relocate was rewritten")
	}
}

func TestMachOKeepsModesAndHardLinks(t *testing.T) {
	exe := macho(typeExecute, dylib(cmdLoad, "@@HOMEBREW_PREFIX@@/opt/x/lib/libx.dylib"))
	r, dir := stage(t, map[string]string{"bin/one": exe})
	if err := r.Chmod(keg+"/bin/one", 0o555); err != nil {
		t.Fatal(err)
	}
	if err := r.Link(keg+"/bin/one", keg+"/bin/two"); err != nil {
		t.Fatal(err)
	}
	if _, err := MachO(r, keg, []string{"bin/one"}, loc); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"bin/one", "bin/two"} {
		if got := read(t, dir, name); !strings.Contains(got, "/opt/brw/opt/x/lib/libx.dylib") {
			t.Errorf("%s was not relocated", name)
		}
	}
	if fi, _ := os.Stat(filepath.Join(dir, keg, "bin/one")); fi.Mode().Perm() != 0o555 {
		t.Errorf("mode = %v", fi.Mode().Perm())
	}
}

func TestMachORelocatesUniversalFilesWithMixedSlices(t *testing.T) {
	// 32 and 64 bit slices, little and big endian, as one file.
	fat, err := os.ReadFile(filepath.Join("..", "machoedit", "testdata", "fat_mixed.macho"))
	if err != nil {
		t.Fatal(err)
	}
	f, err := machoedit.Parse("fat", fat)
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range []func() error{
		func() error {
			return f.ChangeID("@@HOMEBREW_PREFIX@@/opt/x/lib/libx.dylib", machoedit.Options{Strict: true})
		},
		func() error {
			return f.ChangeInstallName("/build/lib/libweak.dylib", "@@HOMEBREW_CELLAR@@/x/1.0/lib/libweak.dylib", machoedit.Options{Strict: true})
		},
		func() error {
			return f.ChangeRpath("/build/rp", "@@HOMEBREW_PREFIX@@/lib", machoedit.Options{Strict: true})
		},
	} {
		if err := step(); err != nil {
			t.Fatal(err)
		}
	}
	r, dir := stage(t, map[string]string{"lib/libx.dylib": string(f.Bytes())})

	modified, err := MachO(r, keg, []string{"lib/libx.dylib"}, loc)
	if err != nil || !reflect.DeepEqual(modified, []string{"lib/libx.dylib"}) {
		t.Fatalf("modified = %v, %v", modified, err)
	}
	got, err := machoedit.Parse("libx.dylib", []byte(read(t, dir, "lib/libx.dylib")))
	if err != nil {
		t.Fatal(err)
	}
	if id, _ := got.DylibID(); id != "/opt/brw/opt/x/lib/libx.dylib" {
		t.Errorf("id = %q", id)
	}
	if want := []string{"/usr/lib/libSystem.B.dylib", "/opt/brw/Cellar/x/1.0/lib/libweak.dylib"}; !reflect.DeepEqual(got.Dylibs(), want) {
		t.Errorf("dylibs = %q, want %q", got.Dylibs(), want)
	}
	if want := []string{"/opt/brw/lib", "/build/rp2"}; !reflect.DeepEqual(got.Rpaths(), want) {
		t.Errorf("rpaths = %q, want %q", got.Rpaths(), want)
	}
}

func TestMachORefusesWhatItCannotEdit(t *testing.T) {
	good := macho(typeExecute, dylib(cmdLoad, "@@HOMEBREW_PREFIX@@/opt/x/lib/libx.dylib"))
	r, dir := stage(t, map[string]string{
		"text":  "#!/bin/sh\necho not a binary\n",
		"fat":   "\xca\xfe\xba\xbe" + strings.Repeat("\x00", 100),
		"good":  good,
		"short": macho(typeExecute, dylib(cmdLoad, "/usr/lib/libSystem.B.dylib")),
	})
	if _, err := MachO(r, keg, []string{"text"}, loc); !errors.Is(err, machoedit.ErrNotMachO) {
		t.Errorf("text file: %v, want ErrNotMachO", err)
	}
	if _, err := MachO(r, keg, []string{"fat"}, loc); !errors.Is(err, machoedit.ErrNotMachO) {
		t.Errorf("universal header without architectures: %v, want ErrNotMachO", err)
	}
	// A failure stops the run, and the files handled before it stay relocated.
	if _, err := MachO(r, keg, []string{"good", "text"}, loc); err == nil {
		t.Error("expected an error")
	}
	if !strings.Contains(read(t, dir, "good"), "/opt/brw/opt/x") {
		t.Error("the earlier file was not relocated")
	}
}

func TestMachOSkipsLikeText(t *testing.T) {
	exe := macho(typeExecute, dylib(cmdLoad, "@@HOMEBREW_PREFIX@@/opt/x/lib/libx.dylib"))
	r, dir := stage(t, map[string]string{"real": exe})
	if err := r.Symlink("real", keg+"/link"); err != nil {
		t.Fatal(err)
	}
	modified, err := MachO(r, keg, []string{"link", "missing", "../escape", "/etc/passwd", ""}, loc)
	if err != nil || len(modified) != 0 {
		t.Errorf("modified = %v, %v", modified, err)
	}
	if read(t, dir, "real") != exe {
		t.Error("a file behind a symlink was relocated")
	}
}

type fakeCodesign struct {
	mu      sync.Mutex
	calls   [][]string
	invalid map[string]bool // files whose --verify reports an invalid signature
	failing map[string]int  // files whose signing fails this many times
}

func (f *fakeCodesign) run(args ...string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, args)
	if args[0] == "--verify" {
		if f.invalid[args[1]] {
			return []byte(args[1] + ": invalid signature (code or signature have been modified)"), errors.New("exit 1")
		}
		return nil, nil
	}
	for _, file := range args[len(signFlags):] {
		if f.failing[file] > 0 {
			f.failing[file]--
			return []byte("replacing existing signature failed"), errors.New("exit 1")
		}
	}
	return nil, nil
}

func (f *fakeCodesign) signed() []string {
	var files []string
	for _, c := range f.calls {
		if c[0] != "--verify" {
			files = append(files, c[len(signFlags):]...)
		}
	}
	slices.Sort(files)
	return files
}

func stagedFixture(t *testing.T, names ...string) (*fsx.Root, string) {
	t.Helper()
	files := map[string]string{}
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join("..", "machoedit", "testdata", name+".macho"))
		if err != nil {
			t.Fatal(err)
		}
		files[name+"/libfoo.dylib"] = string(data)
	}
	return stage(t, files)
}

// recordedSum is the sha256 of what ruby-macho's MachO.codesign! made of the
// fixture, as the machoedit tests record it.
func recordedSum(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "machoedit", "testdata", "expected.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name   string `json:"name"`
		Result struct {
			SHA256 string `json:"sha256"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		if c.Name == name {
			return c.Result.SHA256
		}
	}
	t.Fatalf("no recorded case %q", name)
	return ""
}

func TestSignAdhocSignsLikeRubyMachoAndKeepsHardLinks(t *testing.T) {
	r, dir := stagedFixture(t, "arm64", "fat", "x86_64_le64", "ppc64_be64")
	alias := filepath.Join(dir, keg, "arm64", "alias.dylib")
	if err := os.Link(filepath.Join(dir, keg, "arm64/libfoo.dylib"), alias); err != nil {
		t.Fatal(err)
	}
	if err := r.Chmod(keg+"/fat/libfoo.dylib", 0o444); err != nil {
		t.Fatal(err)
	}
	files := []string{"arm64/libfoo.dylib", "fat/libfoo.dylib", "x86_64_le64/libfoo.dylib", "ppc64_be64/libfoo.dylib"}
	if err := signAdhoc(r, keg, files); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"arm64", "fat", "x86_64_le64", "ppc64_be64"} {
		got := sha256.Sum256([]byte(read(t, dir, name+"/libfoo.dylib")))
		if want := recordedSum(t, name+": sign"); hex.EncodeToString(got[:]) != want {
			t.Errorf("%s: sha256 = %x, ruby-macho made %s", name, got, want)
		}
	}
	if read(t, dir, "arm64/alias.dylib") != read(t, dir, "arm64/libfoo.dylib") {
		t.Error("the other name of a hard linked file was not signed")
	}
	if fi, _ := os.Stat(filepath.Join(dir, keg, "fat/libfoo.dylib")); fi.Mode().Perm() != 0o444 {
		t.Errorf("mode = %v, want the read-only mode back", fi.Mode().Perm())
	}
}

func TestSignAdhocReportsFilesItCannotSignAndSignsTheRest(t *testing.T) {
	r, dir := stagedFixture(t, "x86_64_tight", "arm64")
	if err := r.WriteFile(keg+"/text", []byte("#!/bin/sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := signAdhoc(r, keg, []string{"x86_64_tight/libfoo.dylib", "text", "arm64/libfoo.dylib"})
	var failures SignFailures
	if !errors.As(err, &failures) || len(failures) != 2 {
		t.Fatalf("err = %v, want two failures", err)
	}
	tight, text := filepath.Join(dir, keg, "x86_64_tight/libfoo.dylib"), filepath.Join(dir, keg, "text")
	want := []string{
		"Failed applying an ad-hoc signature to " + text + ":\n" + text + ": signing failed: Unrecognized Mach-O magic: 0x23212f62",
		"Failed applying an ad-hoc signature to " + tight + ":\n" + tight + ": signing failed: Insertion at offset 304 is not valid",
	}
	if !reflect.DeepEqual([]string(failures), want) {
		t.Errorf("failures = %q\nwant       %q", failures, want)
	}
	got := sha256.Sum256([]byte(read(t, dir, "arm64/libfoo.dylib")))
	if hex.EncodeToString(got[:]) != recordedSum(t, "arm64: sign") {
		t.Error("the file after the failures was not signed")
	}
}

func TestCodesignIntelOnlySignsInvalidSignatures(t *testing.T) {
	f := &fakeCodesign{invalid: map[string]bool{"/p/b": true, "/p/d": true}}
	if err := codesign([]string{"/p/a", "/p/b", "/p/c", "/p/d"}, f.run, nil); err != nil {
		t.Fatal(err)
	}
	if got := f.signed(); !reflect.DeepEqual(got, []string{"/p/b", "/p/d"}) {
		t.Errorf("signed %v, want only the invalid ones", got)
	}
}

func TestCodesignRetriesOnAFreshInode(t *testing.T) {
	f := &fakeCodesign{failing: map[string]int{"/p/a": 2, "/p/b": 9},
		invalid: map[string]bool{"/p/a": true, "/p/b": true, "/p/c": true}}
	var refreshed []string
	err := codesign([]string{"/p/a", "/p/b", "/p/c"}, f.run, func(file string) error {
		refreshed = append(refreshed, file)
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "/p/b") || strings.Contains(err.Error(), "/p/a") {
		t.Errorf("error = %v, want one that names only the file that never signed", err)
	}
	slices.Sort(refreshed)
	if !reflect.DeepEqual(refreshed, []string{"/p/a", "/p/b"}) {
		t.Errorf("refreshed %v, want the two files that failed", refreshed)
	}
	if !slices.Contains(f.signed(), "/p/c") {
		t.Error("a good file in the same batch was not signed")
	}
}

func TestSignStagedMakesFilesWritableAndRestoresThem(t *testing.T) {
	exe := macho(typeExecute, dylib(cmdLoad, "/usr/lib/libSystem.B.dylib"))
	r, dir := stage(t, map[string]string{"bin/one": exe, "bin/two": exe})
	for _, f := range []string{"bin/one", "bin/two"} {
		if err := r.Chmod(keg+"/"+f, 0o555); err != nil {
			t.Fatal(err)
		}
	}
	oneAbs := filepath.Join(dir, keg, "bin/one")
	inode := func(p string) uint64 { fi, _ := os.Stat(p); return fi.Sys().(*syscall.Stat_t).Ino }
	before := inode(oneAbs)
	// Linux reuses a freed inode number at once; an open handle keeps it taken.
	held, err := os.Open(oneAbs)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = held.Close() })

	var writable []bool
	failures := 0 // bin/one fails in the batch and on its own, then signs after the new inode
	run := func(args ...string) ([]byte, error) {
		if args[0] == "--verify" {
			return []byte("invalid signature"), errors.New("exit 1")
		}
		fails := false
		for _, file := range args[len(signFlags):] {
			fi, err := os.Stat(file)
			if err != nil {
				return nil, err
			}
			writable = append(writable, fi.Mode().Perm()&0o200 != 0)
			if strings.HasSuffix(file, "bin/one") && failures < 2 {
				fails = true
			}
		}
		if fails {
			failures++
			return []byte("flaky"), errors.New("exit 1")
		}
		return nil, nil
	}
	if err := signStaged(r, keg, []string{"bin/one", "bin/two"}, run); err != nil {
		t.Fatal(err)
	}
	if len(writable) == 0 || slices.Contains(writable, false) {
		t.Errorf("a read only file was passed to codesign: %v", writable)
	}
	for _, f := range []string{"bin/one", "bin/two"} {
		if fi, _ := os.Stat(filepath.Join(dir, keg, f)); fi.Mode().Perm() != 0o555 {
			t.Errorf("%s mode = %v, want 0555 back", f, fi.Mode().Perm())
		}
	}
	if read(t, dir, "bin/one") != exe {
		t.Error("the copy workaround changed the contents")
	}
	if inode(oneAbs) == before {
		t.Error("the retry did not move the file to a new inode")
	}
}

func TestSignStagedKeepsHardLinksWhenCodesignMakesANewInode(t *testing.T) {
	exe := macho(typeExecute, dylib(cmdLoad, "/usr/lib/libSystem.B.dylib"))
	r, dir := stage(t, map[string]string{"bin/fish": exe})
	if err := r.Chmod(keg+"/bin/fish", 0o555); err != nil {
		t.Fatal(err)
	}
	fish, alias := filepath.Join(dir, keg, "bin/fish"), filepath.Join(dir, keg, "bin/fish_indent")
	if err := os.Link(fish, alias); err != nil {
		t.Fatal(err)
	}
	// Apple's codesign writes a new file in place of the one it signs.
	run := func(args ...string) ([]byte, error) {
		if args[0] == "--verify" {
			return []byte("invalid signature"), errors.New("exit 1")
		}
		for _, file := range args[len(signFlags):] {
			data, err := os.ReadFile(file)
			if err != nil {
				return nil, err
			}
			fi, _ := os.Stat(file)
			if err := os.Remove(file); err != nil {
				return nil, err
			}
			if err := os.WriteFile(file, append(data, "signed"...), fi.Mode().Perm()); err != nil {
				return nil, err
			}
		}
		return nil, nil
	}
	if err := signStaged(r, keg, []string{"bin/fish"}, run); err != nil {
		t.Fatal(err)
	}
	a, _ := os.Stat(fish)
	b, _ := os.Stat(alias)
	if !os.SameFile(a, b) {
		t.Error("the link no longer shares a file with the one that was signed")
	}
	if got := read(t, dir, "bin/fish_indent"); got != exe+"signed" {
		t.Errorf("the link has stale contents (%d bytes)", len(got))
	}
	if b.Mode().Perm() != 0o555 {
		t.Errorf("link mode = %v, want 0555", b.Mode().Perm())
	}
}

func TestCodesignNothingToDo(t *testing.T) {
	f := &fakeCodesign{}
	if err := codesign(nil, f.run, nil); err != nil || len(f.calls) != 0 {
		t.Errorf("calls = %v, %v", f.calls, err)
	}
}
