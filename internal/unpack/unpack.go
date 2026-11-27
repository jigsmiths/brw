// Package unpack extracts a downloaded archive as brew's UnpackStrategy does
// for a file that is not a disk image: it picks the strategy from the file's
// contents and runs the same tools.
package unpack

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

// Kind is one of brew's strategies.
type Kind int

const (
	Uncompressed Kind = iota
	Tar
	Gzip
	Lzma
	Xz
	Zstd
	Lzip
	Zip
	Bzip2
	Compress
)

const (
	ustarOffset  = 257
	headerLength = ustarOffset + len("ustar")
	tarLocale    = "LC_ALL=en_US.UTF-8"
	zipTimezone  = "TZ=UTC"
	macosxFolder = "__MACOSX"
	ditto        = "ditto"
)

var (
	gzipMagic     = []byte{0x1f, 0x8b}
	lzmaMagic     = []byte("]\x00\x00\x80\x00")
	xzMagic       = []byte("\xfd7zXZ\x00")
	zstdMagic     = []byte{0x28, 0xb5, 0x2f, 0xfd}
	lzipMagic     = []byte("LZIP")
	zipMagics     = [][]byte{[]byte("PK\x03\x04"), []byte("PK\x05\x06")}
	bzip2Magic    = []byte("BZh")
	compressMagic = []byte{0x1f, 0x9d}
	checksumName  = regexp.MustCompile(`^[\da-f]{64}--`)
	volumeLabel   = regexp.MustCompile(`^   skipping: (.+)  volume label$`)
)

// Detect is UnpackStrategy.detect: the first strategy that can extract the
// file, in brew's order, or Uncompressed.
func Detect(ctx context.Context, file string) (Kind, error) {
	f, err := os.Open(file)
	if err != nil {
		return Uncompressed, err
	}
	defer func() { _ = f.Close() }()
	head := make([]byte, headerLength)
	n, err := io.ReadFull(f, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return Uncompressed, err
	}
	head = head[:n]
	has := func(magic []byte) bool { return bytes.HasPrefix(head, magic) }
	if len(head) >= headerLength && string(head[ustarOffset:headerLength]) == "ustar" {
		return Tar, nil
	}
	if (has(gzipMagic) || has(xzMagic) || has(zstdMagic) || has(lzipMagic) || has(bzip2Magic)) && listsEntries(ctx, file) {
		return Tar, nil
	}
	switch {
	case has(gzipMagic):
		return Gzip, nil
	case has(lzmaMagic):
		return Lzma, nil
	case has(xzMagic):
		return Xz, nil
	case has(zstdMagic):
		return Zstd, nil
	case has(lzipMagic):
		return Lzip, nil
	case has(zipMagics[0]) || has(zipMagics[1]):
		return Zip, nil
	case has(bzip2Magic):
		return Bzip2, nil
	case has(compressMagic):
		return Compress, nil
	}
	return Uncompressed, nil
}

func listsEntries(ctx context.Context, file string) bool {
	out, err := exec.CommandContext(ctx, "tar", "--list", "--file", file).Output()
	return err == nil && len(out) != 0
}

// Extract unpacks file into dest, which it creates, as
// UnpackStrategy.detect(file).extract(to: dest). tempDir is where brew keeps
// HOMEBREW_TEMP.
func Extract(ctx context.Context, file, dest, tempDir string) error {
	kind, err := Detect(ctx, file)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dest, 0o755); err != nil { //fsx:allow the archive's scratch directory, outside the prefix
		return err
	}
	switch kind {
	case Tar, Compress:
		return extractTar(ctx, file, dest, tempDir)
	case Zip:
		return extractZip(ctx, file, dest, tempDir)
	case Uncompressed:
		return copyPreserving(file, filepath.Join(dest, checksumName.ReplaceAllString(filepath.Base(file), "")))
	}
	return extractSingle(ctx, kind, file, dest)
}

func extractTar(ctx context.Context, file, dest, tempDir string) error {
	archive := file
	if hasMagic(file, zstdMagic) {
		tmp, err := os.MkdirTemp(tempDir, "homebrew-tar") //fsx:allow brew's Dir.mktmpdir in HOMEBREW_TEMP
		if err != nil {
			return err
		}
		defer func() { _ = os.RemoveAll(tmp) }() //fsx:allow brew's Dir.mktmpdir in HOMEBREW_TEMP
		if err := extractSingle(ctx, Zstd, file, tmp); err != nil {
			return err
		}
		entries, err := os.ReadDir(tmp)
		if err != nil || len(entries) == 0 {
			return fmt.Errorf("%s: nothing came out of the zstd file: %w", file, err)
		}
		archive = filepath.Join(tmp, entries[0].Name())
	}
	return run(ctx, []string{tarLocale}, "tar", "--extract", "--no-same-owner", "--file", archive, "--directory", dest)
}

func hasMagic(file string, magic []byte) bool {
	f, err := os.Open(file)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	head := make([]byte, len(magic))
	_, err = io.ReadFull(f, head)
	return err == nil && bytes.Equal(head, magic)
}

// singleFileTools are the commands that decompress one file in place.
var singleFileTools = map[Kind][]string{
	Gzip:  {"gunzip", "-q", "-N", "--"},
	Bzip2: {"bzip2", "-q", "-d"},
	Xz:    {"unxz", "-q", "-T0", "--"},
	Lzma:  {"unlzma", "-q", "--"},
	Zstd:  {"unzstd", "-q", "-T0", "--rm", "--"},
	Lzip:  {"lzip", "-d", "-q"},
}

func extractSingle(ctx context.Context, kind Kind, file, dest string) error {
	target := filepath.Join(dest, filepath.Base(file))
	if err := copyPreserving(file, target); err != nil {
		return err
	}
	cmd := singleFileTools[kind]
	return run(ctx, nil, cmd[0], append(cmd[1:], target)...)
}

// extractZip is unzip, and on macOS brew's extension of the zip strategy: ditto
// reads what unzip cannot, and volume labels are moved out of ditto's own extraction.
func extractZip(ctx context.Context, file, dest, tempDir string) error {
	cmd := exec.CommandContext(ctx, "unzip", "-qq", "-o", file, "-d", dest)
	cmd.Env = append(os.Environ(), zipTimezone)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if runtime.GOOS == "darwin" && strings.Contains(stderr.String(), "End-of-central-directory signature not found.") {
			return run(ctx, nil, ditto, "-x", "-k", file, dest)
		}
		return &commandError{name: "unzip", err: err, output: stderr.String()}
	}
	if err := os.RemoveAll(filepath.Join(dest, macosxFolder)); err != nil { //fsx:allow the archive's scratch directory, outside the prefix
		return err
	}
	if runtime.GOOS != "darwin" {
		return nil
	}
	var volumes []string
	for line := range strings.SplitSeq(strings.TrimSpace(stderr.String()), "\n") {
		if m := volumeLabel.FindStringSubmatch(line); m != nil {
			volumes = append(volumes, m[1])
		}
	}
	return moveVolumes(ctx, volumes, file, dest, tempDir)
}

func moveVolumes(ctx context.Context, volumes []string, file, dest, tempDir string) error {
	if len(volumes) == 0 {
		return nil
	}
	tmp, err := os.MkdirTemp(tempDir, "homebrew-zip") //fsx:allow brew's Dir.mktmpdir in HOMEBREW_TEMP
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmp) }() //fsx:allow brew's Dir.mktmpdir in HOMEBREW_TEMP
	if err := run(ctx, nil, ditto, "-x", "-k", file, tmp); err != nil {
		return err
	}
	for _, v := range volumes {
		name := filepath.Base(v)
		if _, err := os.Lstat(filepath.Join(tmp, name)); err != nil {
			continue
		}
		target := filepath.Join(dest, name)
		if fi, err := os.Lstat(target); err == nil && fi.Mode()&os.ModeSymlink != 0 {
			_ = os.Remove(target) //fsx:allow the archive's scratch directory, outside the prefix
		}
		if err := os.Rename(filepath.Join(tmp, name), target); err != nil { //fsx:allow the archive's scratch directory, outside the prefix
			return err
		}
	}
	return nil
}

func copyPreserving(src, dst string) (err error) {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	fi, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, fi.Mode().Perm()) //fsx:allow the archive's scratch directory, outside the prefix
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, out.Close()) }()
	if _, err = io.Copy(out, in); err != nil {
		return err
	}
	if err = out.Chmod(fi.Mode().Perm()); err != nil {
		return err
	}
	return os.Chtimes(dst, fi.ModTime(), fi.ModTime()) //fsx:allow the archive's scratch directory, outside the prefix
}

type commandError struct {
	name   string
	err    error
	output string
}

func (e *commandError) Error() string {
	return fmt.Sprintf("%s failed: %v: %s", e.name, e.err, strings.TrimSpace(e.output))
}

func (e *commandError) Unwrap() error { return e.err }

func run(ctx context.Context, env []string, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return &commandError{name: name, err: err, output: string(out)}
	}
	return nil
}
