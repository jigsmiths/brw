package poststep

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"os/user"
	"path/filepath"
	"strconv"
	"syscall"
)

const (
	compactDirPrefix  = "s-"
	compactNameChars  = 8
	alphanumerics     = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
	privateDirMode    = 0o700
	ownerReadWrite    = 0o600
	maxUnbiasedRandom = 256 - 256%len(alphanumerics)
)

func randomAlphanumerics(n int) (string, error) {
	name := make([]byte, 0, n)
	buf := make([]byte, n)
	for len(name) < n {
		if _, err := rand.Read(buf); err != nil {
			return "", err
		}
		for _, b := range buf {
			if int(b) < maxUnbiasedRandom && len(name) < n {
				name = append(name, alphanumerics[int(b)%len(alphanumerics)])
			}
		}
	}
	return string(name), nil
}

// newSandboxDir is Mktemp.new("sandbox", compact: true): short, so the socket inside stays under the path limit.
func newSandboxDir(parent, brewFile string, warn func(message string)) (string, error) {
	for {
		suffix, err := randomAlphanumerics(compactNameChars)
		if err != nil {
			return "", err
		}
		dir := filepath.Join(parent, compactDirPrefix+suffix)
		err = os.Mkdir(dir, privateDirMode) //fsx:allow brew's Mktemp for the sandbox, outside the prefix
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		setSandboxDirGroup(dir, brewFile, warn)
		return dir, nil
	}
}

// setSandboxDirGroup gives the directory the group of brew's file when this process owns it, else this process's group.
func setSandboxDirGroup(dir, brewFile string, warn func(message string)) {
	gid := os.Getgid()
	if fi, err := os.Stat(brewFile); err == nil {
		if st, ok := fi.Sys().(*syscall.Stat_t); ok && int(st.Gid) == os.Getegid() {
			gid = int(st.Gid)
		}
	}
	err := os.Chown(dir, -1, gid) //fsx:allow brew's Mktemp for the sandbox, outside the prefix
	if !errors.Is(err, syscall.EPERM) {
		return
	}
	group := strconv.Itoa(gid)
	if g, lookupErr := user.LookupGroupId(group); lookupErr == nil {
		group = g.Name
	}
	warn(fmt.Sprintf("Failed setting group %q on %s", group, dir))
}

// chmodRemoveAll is Mktemp#chmod_rm_rf, which skips what it cannot remove, and ignores Ctrl-C meanwhile.
func chmodRemoveAll(path string) {
	signal.Ignore(os.Interrupt)
	defer signal.Reset(os.Interrupt)
	removeSkippingFailures(path)
}

func removeSkippingFailures(path string) {
	fi, err := os.Lstat(path)
	if err != nil {
		return
	}
	if !fi.IsDir() {
		_ = os.Remove(path) //fsx:allow brew's Mktemp for the sandbox, outside the prefix
		return
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && int(st.Uid) == os.Geteuid() {
		_ = os.Chmod(path, fi.Mode().Perm()|ownerReadWrite) //fsx:allow brew's Mktemp for the sandbox, outside the prefix
	}
	entries, _ := os.ReadDir(path)
	for _, e := range entries {
		removeSkippingFailures(filepath.Join(path, e.Name()))
	}
	_ = os.Remove(path) //fsx:allow brew's Mktemp for the sandbox, outside the prefix
}
