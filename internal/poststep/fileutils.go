package poststep

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/jigsmiths/brw/internal/fsx"
)

// What Ruby's FileUtils, Dir and File do, so that a step behaves and fails as it does in brew.

const (
	stepDirMode  fs.FileMode = 0o777
	stepFileMode fs.FileMode = 0o666
	keepModeBits             = fs.ModePerm | fs.ModeSticky
)

var processUmask = func() fs.FileMode {
	old := syscall.Umask(0)
	syscall.Umask(old)
	return fs.FileMode(old)
}()

// rubyError reads as Ruby's Errno exceptions do: "No such file or directory @ rb_sysopen - /path".
type rubyError struct {
	errno   syscall.Errno
	message string
}

func (e *rubyError) Error() string { return e.message }
func (e *rubyError) Unwrap() error { return e.errno }

func errnoOf(err error) (syscall.Errno, bool) {
	var en syscall.Errno
	switch {
	case errors.As(err, &en):
		return en, true
	case errors.Is(err, fsx.ErrExists), errors.Is(err, fs.ErrExist):
		return syscall.EEXIST, true
	case errors.Is(err, fs.ErrNotExist):
		return syscall.ENOENT, true
	case errors.Is(err, fs.ErrPermission):
		return syscall.EACCES, true
	}
	return 0, false
}

func strerror(en syscall.Errno) string {
	s := en.Error()
	return strings.ToUpper(s[:1]) + s[1:]
}

// rubyErr names the C function Ruby failed in and its arguments; an error without an errno stays as it is.
func rubyErr(err error, function string, args ...string) error {
	if err == nil {
		return nil
	}
	en, ok := errnoOf(err)
	if !ok {
		return err
	}
	where := strings.Join(args, ", ")
	if len(args) > 1 {
		where = "(" + where + ")"
	}
	return &rubyError{en, fmt.Sprintf("%s @ %s - %s", strerror(en), function, where)}
}

// errnoPath is `raise Errno::X, path`.
func errnoPath(en syscall.Errno, path string) error {
	return &rubyError{en, strerror(en) + " - " + path}
}

func isDir(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.IsDir()
}

func pathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func sameFile(a, b string) bool {
	x, err := os.Stat(a)
	if err != nil {
		return false
	}
	y, err := os.Stat(b)
	return err == nil && os.SameFile(x, y)
}

func isSymlink(path string) bool {
	fi, err := os.Lstat(path)
	return err == nil && fi.Mode()&fs.ModeSymlink != 0
}

// mkdirAll is FileUtils.mkdir_p.
func (r *runner) mkdirAll(abs string) error {
	var missing []string
	for p := abs; !isDir(p) && filepath.Dir(p) != p; p = filepath.Dir(p) {
		missing = append(missing, p)
	}
	for _, dir := range slices.Backward(missing) {
		if err := r.mkdir(dir); err != nil && !isDir(dir) {
			return err
		}
	}
	return nil
}

// mkdir is Dir.mkdir.
func (r *runner) mkdir(abs string) error {
	if rel, ok := r.within(abs); ok {
		return rubyErr(r.c.Root.Mkdir(rel, stepDirMode), "dir_s_mkdir", abs)
	}
	return rubyErr(os.Mkdir(abs, stepDirMode), "dir_s_mkdir", abs) //fsx:allow brew's Pathname#mkdir on a path the step named
}

// rmF is FileUtils.rm_f: it never fails.
func (r *runner) rmF(abs string) { _ = r.removeAny(abs) }

// rmRF is FileUtils.rm_rf: it never fails. A path that ends in "." is emptied, as it cannot be removed.
func (r *runner) rmRF(abs string) {
	if !strings.HasSuffix(abs, string(filepath.Separator)+".") {
		_ = r.removeTree(abs)
		return
	}
	entries, _ := os.ReadDir(abs)
	for _, e := range entries {
		_ = r.removeTree(filepath.Join(abs, e.Name()))
	}
}

// fileSymlink is File.symlink.
func (r *runner) fileSymlink(text, dest string) error {
	err := r.symlinkAt(text, dest)
	if en, ok := errnoOf(err); ok && en == syscall.EEXIST {
		return rubyErr(err, "syserr_fail2_in", dest)
	}
	return rubyErr(err, "rb_file_s_symlink", text, dest)
}

func (r *runner) chtimes(abs string, mtime time.Time) error {
	if rel, ok := r.within(abs); ok {
		return r.c.Root.Chtimes(rel, mtime, mtime)
	}
	return os.Chtimes(abs, mtime, mtime) //fsx:allow brew's File.utime on a path the step named
}

// followLink is where a write to a symlink lands, which may be a path that is not there yet.
func followLink(abs string) string {
	for range maxLinkDepth {
		if !isSymlink(abs) {
			break
		}
		text, err := os.Readlink(abs)
		if err != nil {
			break
		}
		if !filepath.IsAbs(text) {
			text = filepath.Join(filepath.Dir(abs), text)
		}
		abs = text
	}
	return abs
}

const maxLinkDepth = 40

// fuTouch is FileUtils.touch.
func (r *runner) fuTouch(abs string) error {
	abs = followLink(abs)
	err := r.chtimes(abs, time.Now())
	if !errors.Is(err, fs.ErrNotExist) {
		return rubyErr(err, "apply2files", abs)
	}
	return rubyErr(r.writeFile(abs, nil, stepFileMode&^processUmask), "rb_sysopen", abs)
}

// fuMv is FileUtils.mv for a source and a target that may be a directory to move into.
func (r *runner) fuMv(source, target string, force bool) error {
	dest := target
	if isDir(target) {
		dest = filepath.Join(target, filepath.Base(source))
	}
	return r.fuMvTo(source, dest, force)
}

// fuMvEach is FileUtils.mv with a list of sources and a directory.
func (r *runner) fuMvEach(sources []string, dir string, force bool) error {
	for _, s := range sources {
		if err := r.fuMvTo(s, filepath.Join(dir, filepath.Base(s)), force); err != nil {
			return err
		}
	}
	return nil
}

func (r *runner) fuMvTo(source, dest string, force bool) error {
	if sameFile(source, dest) {
		return fmt.Errorf("same file: %s and %s", source, dest)
	}
	err := func() error {
		if isDir(dest) {
			return errnoPath(syscall.EEXIST, dest)
		}
		return r.rubyRename(source, dest)
	}()
	if _, ok := errnoOf(err); ok && force {
		return nil
	}
	return err
}

func (r *runner) rubyRename(source, dest string) error {
	err := r.replaceRename(source, dest)
	if en, ok := errnoOf(err); ok && (en == syscall.EXDEV || en == syscall.EPERM) {
		if err := r.copyEntry(source, dest, true, false, false); err != nil {
			return err
		}
		return r.removeTree(source)
	}
	return rubyErr(err, "rb_file_s_rename", source, dest)
}

// replaceRename is rename(2): it replaces a file and fails across the prefix boundary like across disks.
func (r *runner) replaceRename(source, dest string) error {
	sRel, sIn := r.within(source)
	dRel, dIn := r.within(dest)
	switch {
	case !sIn && !dIn:
		return os.Rename(source, dest) //fsx:allow brew's FileUtils.mv on paths the step named
	case sIn != dIn:
		return syscall.EXDEV
	}
	si, err := os.Lstat(source)
	if err != nil {
		return err
	}
	if di, err := os.Lstat(dest); err == nil {
		switch {
		case di.IsDir() && !si.IsDir():
			return syscall.EISDIR
		case !di.IsDir() && si.IsDir():
			return syscall.ENOTDIR
		case di.IsDir():
			if entries, _ := os.ReadDir(dest); len(entries) > 0 {
				return syscall.ENOTEMPTY
			}
		}
		if err := r.c.Root.Remove(dRel); err != nil {
			return err
		}
	}
	return r.c.Root.Rename(sRel, dRel)
}

// fuCp is FileUtils.cp for one file and a target that may be a directory to copy into.
func (r *runner) fuCp(source, target string) error {
	dest := target
	if isDir(target) {
		dest = filepath.Join(target, filepath.Base(source))
	}
	if sameFile(source, dest) {
		return fmt.Errorf("same file: %s and %s", source, dest)
	}
	return r.copyFileRb(source, dest, false)
}

// fuCpR is FileUtils.cp_r, which follows a symlink given as the source.
func (r *runner) fuCpR(source, target string, removeDestination bool) error {
	dest := target
	if isDir(target) {
		dest = filepath.Join(target, filepath.Base(source))
	}
	if sameFile(source, dest) {
		return fmt.Errorf("same file: %s and %s", source, dest)
	}
	return r.copyEntry(source, dest, false, true, removeDestination)
}

// copyEntry is FileUtils.copy_entry.
func (r *runner) copyEntry(source, dest string, preserve, dereferenceRoot, removeDestination bool) error {
	if dereferenceRoot {
		real, err := filepath.EvalSymlinks(source)
		if err != nil {
			return rubyErr(err, "rb_check_realpath_internal", source)
		}
		source = real
	}
	return r.copyNode(source, dest, preserve, removeDestination)
}

func (r *runner) copyNode(source, dest string, preserve, removeDestination bool) error {
	fi, err := os.Lstat(source)
	if err != nil {
		return rubyErr(err, "rb_file_s_lstat", source)
	}
	if removeDestination {
		if di, err := os.Stat(dest); (err == nil && di.Mode().IsRegular()) || isSymlink(dest) {
			if err := r.removeAny(dest); err != nil {
				return rubyErr(err, "apply2files", dest)
			}
		}
	}
	switch {
	case fi.Mode().IsRegular():
		err = r.copyFileRb(source, dest, false)
	case fi.IsDir():
		return r.copyDirectory(source, dest, fi, preserve, removeDestination)
	case fi.Mode()&fs.ModeSymlink != 0:
		text, rerr := os.Readlink(source)
		if rerr != nil {
			return rubyErr(rerr, "rb_readlink", source)
		}
		return r.fileSymlink(text, dest)
	case fi.Mode()&fs.ModeDevice != 0:
		return errors.New("cannot handle device file")
	case fi.Mode()&fs.ModeSocket != 0:
		return errors.New("cannot handle socket")
	case fi.Mode()&fs.ModeNamedPipe != 0:
		return errors.New("cannot handle FIFO")
	default:
		return fmt.Errorf("unknown file type: %s", source)
	}
	if err != nil || !preserve {
		return err
	}
	return r.copyMetadata(fi, dest)
}

func (r *runner) copyDirectory(source, dest string, fi fs.FileInfo, preserve, removeDestination bool) error {
	if !pathExists(dest) && strings.HasPrefix(filepath.Dir(dest)+string(filepath.Separator), source+string(filepath.Separator)) {
		return fmt.Errorf("cannot copy directory %s to itself %s", source, dest)
	}
	if err := r.mkdir(dest); err != nil && !isDir(dest) {
		return err
	}
	entries, err := os.ReadDir(source)
	if err != nil {
		return rubyErr(err, "dir_initialize", source)
	}
	for _, e := range entries {
		if err := r.copyNode(filepath.Join(source, e.Name()), filepath.Join(dest, e.Name()), preserve, removeDestination); err != nil {
			return err
		}
	}
	if !preserve {
		return nil
	}
	return r.copyMetadata(fi, dest)
}

// copyMetadata keeps the times and mode; the owner is left to the user the process runs as.
func (r *runner) copyMetadata(fi fs.FileInfo, dest string) error {
	if err := r.chtimes(dest, fi.ModTime()); err != nil {
		return rubyErr(err, "apply2files", dest)
	}
	mode := fi.Mode() & (keepModeBits)
	return rubyErr(r.chmod(dest, mode), "apply2files", dest)
}

// copyFileRb is FileUtils.copy_file: an existing file is written in place, so it keeps its mode.
func (r *runner) copyFileRb(source, dest string, preserve bool) error {
	f, err := os.Open(source)
	if err != nil {
		return rubyErr(err, "rb_sysopen", source)
	}
	defer func() { _ = f.Close() }()
	fi, err := f.Stat()
	if err != nil {
		return rubyErr(err, "rb_sysopen", source)
	}
	var data io.Reader = f
	if fi.IsDir() {
		data = strings.NewReader("")
	}
	if err := r.createFile(dest, data, fi.Mode().Perm()); err != nil {
		return rubyErr(err, "rb_sysopen", dest)
	}
	if fi.IsDir() {
		return errnoPath(syscall.EISDIR, "read")
	}
	if !preserve {
		return nil
	}
	return r.copyMetadata(fi, dest)
}

// createFile is File.open(path, "wb", mode): it truncates a file that is there and keeps its mode.
func (r *runner) createFile(abs string, data io.Reader, mode fs.FileMode) error {
	abs = followLink(abs)
	existing, err := os.Stat(abs)
	exists := err == nil
	if !exists {
		mode &^= processUmask
	} else {
		mode = existing.Mode().Perm()
	}
	if rel, ok := r.within(abs); ok {
		if exists {
			if err := r.c.Root.Remove(rel); err != nil {
				return err
			}
		}
		return r.c.Root.WriteFrom(rel, data, mode, time.Time{})
	}
	f, err := os.OpenFile(abs, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode) //fsx:allow brew's File.open on a path the step named
	if err != nil {
		return err
	}
	_, err = io.Copy(f, data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// atomicWriteFile is Pathname#atomic_write: a new file replaces the old one and has its mode.
func (r *runner) atomicWriteFile(abs string, content []byte) error {
	mode := stepFileMode &^ processUmask
	if fi, err := os.Stat(abs); err == nil {
		mode = fi.Mode().Perm()
	}
	temp := filepath.Join(filepath.Dir(abs), fmt.Sprintf(".%s%s-%d-%d", filepath.Base(abs), time.Now().Format(scratchDirDate), os.Getpid(), time.Now().UnixNano()))
	if err := r.writeFile(temp, content, mode); err != nil {
		return rubyErr(err, "rb_sysopen", temp)
	}
	if err := r.chmod(temp, mode); err != nil {
		r.rmF(temp)
		return rubyErr(err, "apply2files", temp)
	}
	if err := r.replaceRename(temp, abs); err != nil {
		r.rmF(temp)
		return rubyErr(err, "rb_file_s_rename", temp, abs)
	}
	return nil
}
