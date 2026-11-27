package unpack

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const setupPy = "print(\"setup\")\n"

func needs(t *testing.T, tools ...string) {
	t.Helper()
	for _, tool := range tools {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
}

func fixture(t *testing.T, name string) string {
	t.Helper()
	abs, err := filepath.Abs(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return abs
}

func slurp(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestExtractUnpacksEveryArchiveTypeByItsContents(t *testing.T) {
	for _, tc := range []struct {
		file  string
		kind  Kind
		tools []string
	}{
		{"pkg.tar", Tar, []string{"tar"}},
		{"pkg.tar.gz", Tar, []string{"tar"}},
		{"pkg.tar.bz2", Tar, []string{"tar", "bzip2"}},
		{"pkg.tar.xz", Tar, []string{"tar", "xz"}},
		{"pkg.tar.zst", Tar, []string{"tar", "unzstd"}},
		{"pkg.zip", Zip, []string{"unzip"}},
	} {
		t.Run(tc.file, func(t *testing.T) {
			needs(t, tc.tools...)
			// A name that says nothing: the contents decide, as in brew.
			named := filepath.Join(t.TempDir(), "setuptools.tar.gz")
			if err := os.Symlink(fixture(t, tc.file), named); err != nil {
				t.Fatal(err)
			}
			kind, err := Detect(context.Background(), named)
			if err != nil || kind != tc.kind {
				t.Fatalf("Detect = %v, %v, want %v", kind, err, tc.kind)
			}
			dest := filepath.Join(t.TempDir(), "out")
			if err := Extract(context.Background(), named, dest, t.TempDir()); err != nil {
				t.Fatal(err)
			}
			if got := slurp(t, filepath.Join(dest, "pkg-1.0/setup.py")); got != setupPy {
				t.Errorf("setup.py = %q", got)
			}
			if got := slurp(t, filepath.Join(dest, "pkg-1.0/sub/data.txt")); got != "data\n" {
				t.Errorf("data.txt = %q", got)
			}
			if _, err := os.Stat(filepath.Join(dest, "__MACOSX")); err == nil {
				t.Error("__MACOSX was left behind")
			}
		})
	}
}

func TestExtractDecompressesSingleFiles(t *testing.T) {
	for _, tc := range []struct {
		file  string
		kind  Kind
		tools []string
	}{
		{"setup.py.gz", Gzip, []string{"gunzip"}},
		{"setup.py.bz2", Bzip2, []string{"bzip2"}},
		{"plain.txt", Uncompressed, nil},
	} {
		t.Run(tc.file, func(t *testing.T) {
			needs(t, tc.tools...)
			kind, err := Detect(context.Background(), fixture(t, tc.file))
			if err != nil || kind != tc.kind {
				t.Fatalf("Detect = %v, %v, want %v", kind, err, tc.kind)
			}
			dest := t.TempDir()
			if err := Extract(context.Background(), fixture(t, tc.file), dest, t.TempDir()); err != nil {
				t.Fatal(err)
			}
			entries, _ := os.ReadDir(dest)
			if len(entries) != 1 {
				t.Fatalf("extracted %d entries", len(entries))
			}
			if got := slurp(t, filepath.Join(dest, entries[0].Name())); got != setupPy {
				t.Errorf("%s = %q", entries[0].Name(), got)
			}
		})
	}
}

func TestExtractDropsAChecksumPrefixFromAnUncompressedFile(t *testing.T) {
	src := filepath.Join(t.TempDir(), "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef--notes.txt")
	if err := os.WriteFile(src, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	if err := Extract(context.Background(), src, dest, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if slurp(t, filepath.Join(dest, "notes.txt")) != "x" {
		t.Error("notes.txt was not made")
	}
}

func TestExtractReportsWhatTheToolSays(t *testing.T) {
	needs(t, "unzip")
	bad := filepath.Join(t.TempDir(), "bad.zip")
	if err := os.WriteFile(bad, append([]byte("PK\x03\x04"), make([]byte, 64)...), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Extract(context.Background(), bad, t.TempDir(), t.TempDir()); err == nil {
		t.Error("a broken zip was accepted")
	}
}
