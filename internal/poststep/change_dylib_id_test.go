package poststep

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

const (
	machoTestdata = "../machoedit/testdata"
	longDylibID   = "/opt/homebrew/Cellar/foo/1.2.3/lib/libfoo.1.dylib"
	arm64GOARCH   = "arm64"
	intelGOARCH   = "amd64"
)

// recorded is what ruby-macho, run by brew's portable Ruby, did in the case
// the machoedit tests record under this name.
func recorded(t *testing.T, name string) (sha, message string) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(machoTestdata, "expected.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name   string `json:"name"`
		Result struct {
			SHA256  string `json:"sha256"`
			Message string `json:"message"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		if c.Name == name {
			return c.Result.SHA256, c.Result.Message
		}
	}
	t.Fatalf("no recorded case %q", name)
	return "", ""
}

// fixtureAs copies a stored Mach-O to dir/libfoo.dylib, the name the recorded
// signatures were made for.
func fixtureAs(t *testing.T, dir, name string, mode os.FileMode) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(machoTestdata, name+".macho"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "libfoo.dylib")
	if err := os.WriteFile(path, data, mode); err != nil {
		t.Fatal(err)
	}
	return path
}

func (f *sudoFixture) changeID(path, id string) error {
	f.t.Helper()
	return f.run(fmt.Sprintf(`[{"type":"change_dylib_id","source":%s,"id":%q}]`, f.spec(path), id))
}

func sum(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s := sha256.Sum256(data)
	return hex.EncodeToString(s[:])
}

func TestChangeDylibIDMatchesRubyMachoOnAppleSilicon(t *testing.T) {
	for _, fixture := range []string{"arm64", "x86_64", "fat", "fat64", "exe_arm64", "arm64_runtime", "i386_le32", "ppc64_be64", "fat_mixed"} {
		t.Run(fixture, func(t *testing.T) {
			f := newSudoFixture(t)
			f.ctx.GOARCH = arm64GOARCH
			lib := fixtureAs(t, f.dir, fixture, 0o444)
			if err := f.changeID(lib, longDylibID); err != nil {
				t.Fatal(err)
			}
			want, _ := recorded(t, fixture+": id then sign")
			if got := sum(t, lib); got != want {
				t.Errorf("sha256 = %s, ruby-macho made %s", got, want)
			}
			if fi, _ := os.Stat(lib); fi.Mode().Perm() != 0o444 {
				t.Errorf("mode = %v, want the read-only mode restored", fi.Mode())
			}
			if len(f.stub.cmds) != 0 {
				t.Errorf("ran %v; brew signs in Ruby, not with codesign", f.stub.cmds)
			}
		})
	}
}

func TestChangeDylibIDDoesNotSignOnIntelAndMatchesRubyMacho(t *testing.T) {
	for _, fixture := range []string{"arm64", "x86_64", "fat", "fat64", "ppc_be32"} {
		t.Run(fixture, func(t *testing.T) {
			f := newSudoFixture(t)
			f.ctx.GOARCH = intelGOARCH
			lib := fixtureAs(t, f.dir, fixture, 0o644)
			if err := f.changeID(lib, longDylibID); err != nil {
				t.Fatal(err)
			}
			want, _ := recorded(t, fixture+": id long")
			if got := sum(t, lib); got != want {
				t.Errorf("sha256 = %s, ruby-macho made %s", got, want)
			}
			if len(f.stub.cmds) != 0 {
				t.Errorf("ran %v", f.stub.cmds)
			}
		})
	}
}

func TestChangeDylibIDKeepsTheOtherNamesOfAHardLinkedFile(t *testing.T) {
	f := newSudoFixture(t)
	f.ctx.GOARCH = intelGOARCH
	lib := fixtureAs(t, f.dir, "x86_64", 0o644)
	other := filepath.Join(f.dir, "libfoo.1.dylib")
	if err := os.Link(lib, other); err != nil {
		t.Fatal(err)
	}
	if err := f.changeID(lib, longDylibID); err != nil {
		t.Fatal(err)
	}
	want, _ := recorded(t, "x86_64: id long")
	for _, p := range []string{lib, other} {
		if got := sum(t, p); got != want {
			t.Errorf("%s: sha256 = %s, want the edited file %s", p, got, want)
		}
	}
	a, _ := os.Stat(lib)
	b, _ := os.Stat(other)
	if !os.SameFile(a, b) || a.Sys().(*syscall.Stat_t).Nlink != 2 {
		t.Error("the hard link was broken")
	}
}

func TestChangeDylibIDKeepsHardLinksInsideThePrefix(t *testing.T) {
	f := newSudoFixture(t)
	f.ctx.GOARCH = arm64GOARCH
	dir := filepath.Join(f.prefix, "Cellar/pkg/1.2.3-1/lib")
	f.mkdir("Cellar/pkg/1.2.3-1/lib")
	lib := fixtureAs(t, dir, "arm64", 0o644)
	other := filepath.Join(dir, "libfoo.1.dylib")
	if err := os.Link(lib, other); err != nil {
		t.Fatal(err)
	}
	f.mustRun(fmt.Sprintf(`[{"type":"change_dylib_id","source":%s,"id":%q}]`, f.spec(lib), longDylibID))
	want, _ := recorded(t, "arm64: id then sign")
	for _, p := range []string{lib, other} {
		if got := sum(t, p); got != want {
			t.Errorf("%s: sha256 = %s, want %s", p, got, want)
		}
	}
}

func TestChangeDylibIDFailsLikeRubyMacho(t *testing.T) {
	for _, tc := range []struct {
		fixture, id, recordedCase string
		goarch                    string
	}{
		{"x86_64_tight", "/build/lib/libfoo.dylibX", "tight: id 24", intelGOARCH},
		{"arm64_pad0", "/" + strings.Repeat("a", 55), "pad0: id of 56 bytes", arm64GOARCH},
		{"x86_64_tight", "/f.dylib", "tight: id shorter then sign", arm64GOARCH},
	} {
		t.Run(tc.recordedCase, func(t *testing.T) {
			f := newSudoFixture(t)
			f.ctx.GOARCH = tc.goarch
			lib := fixtureAs(t, f.dir, tc.fixture, 0o644)
			before := sum(t, lib)
			err := f.changeID(lib, tc.id)
			if err == nil {
				t.Fatal("succeeded")
			}
			_, message := recorded(t, tc.recordedCase)
			if want := strings.ReplaceAll(message, "{path}", lib); !strings.HasSuffix(err.Error(), ": "+want) {
				t.Errorf("error = %q\nwant it to end with %q", err, want)
			}
			if tc.goarch == intelGOARCH && sum(t, lib) != before {
				t.Error("a file that could not take the change was written")
			}
		})
	}
}

func TestChangeDylibIDOnAnUnreadableSourceSaysSo(t *testing.T) {
	f := newSudoFixture(t)
	err := f.changeID(filepath.Join(f.dir, "missing.dylib"), "/x")
	if err == nil || !strings.Contains(err.Error(), "no such file") {
		t.Errorf("err = %v", err)
	}
}
