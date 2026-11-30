package poststep

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const selfDir = "brw-self"

// ChildExecutable runs a prefix brw from a cache copy, since upgrading brw's own cask moves it before its steps run.
func ChildExecutable(prefix, cache string) string {
	self, err := os.Executable()
	if err != nil {
		self = os.Args[0]
	}
	return childExecutable(self, prefix, cache)
}

func childExecutable(self, prefix, cache string) string {
	resolved, err := filepath.EvalSymlinks(self)
	if err != nil {
		return self
	}
	root, err := filepath.EvalSymlinks(prefix)
	if err != nil {
		return self
	}
	if rel, err := filepath.Rel(root, resolved); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return self
	}
	dst := filepath.Join(cache, selfDir, "brw")
	if same(resolved, dst) {
		return dst
	}
	if err := placeCopy(resolved, dst); err != nil {
		return self
	}
	return dst
}

func same(a, b string) bool {
	fa, err := os.Stat(a)
	if err != nil {
		return false
	}
	fb, err := os.Stat(b)
	return err == nil && os.SameFile(fa, fb)
}

func placeCopy(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), dirMode); err != nil { //fsx:allow brw's own cache
		return err
	}
	tmp := fmt.Sprintf("%s.%d", dst, os.Getpid())
	_ = os.Remove(tmp)                        //fsx:allow brw's own cache
	if err := os.Link(src, tmp); err != nil { //fsx:allow brw's own cache
		if err := copyExecutable(src, tmp); err != nil {
			_ = os.Remove(tmp) //fsx:allow brw's own cache
			return err
		}
	}
	return os.Rename(tmp, dst) //fsx:allow brw's own cache
}

func copyExecutable(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, executableMode) //fsx:allow brw's own cache
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
