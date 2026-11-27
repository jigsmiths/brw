package poststep

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
)

const (
	backupDir      = ".homebrew-backups"
	accessRead     = 0x4
	backupMissing  = "Expected cask backup is missing:\n"
	scratchMissing = "the temporary directory is not known"
)

// caskTemp is Cask#temp, made when a step first needs it.
func (r *runner) caskTemp() (string, error) {
	if r.c.Scratch == nil {
		return "", errorString(scratchMissing)
	}
	return r.c.Scratch.Dir()
}

type errorString string

func (e errorString) Error() string { return string(e) }

// backupMarker is where a path inside a cask's scratch directory records that it holds a backup.
func (r *runner) backupMarker(path string) (string, bool) {
	if !r.c.cask() {
		return "", false
	}
	temp, err := r.caskTemp()
	if err != nil {
		r.fail(err)
	}
	dir, err := filepath.Abs(temp)
	if err != nil {
		r.fail(err)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		r.fail(err)
	}
	if abs != dir && !strings.HasPrefix(abs, dir+string(filepath.Separator)) {
		return "", false
	}
	sum := sha256.Sum256([]byte(abs))
	return filepath.Join(dir, backupDir, hex.EncodeToString(sum[:])), true
}

// checkBackup refuses a move out of the scratch directory of something that was moved in and is gone.
func (r *runner) checkBackup(s step) error {
	if s.Type != "move" || !r.c.cask() {
		return nil
	}
	if s.Source == nil {
		return missingKey("source")
	}
	source, err := r.resolve(*s.Source)
	if err != nil {
		return err
	}
	marker, ok := r.backupMarker(source)
	if !ok {
		return nil
	}
	if _, err := os.Lstat(marker); err != nil {
		return nil
	}
	if !pathExists(source) && !isSymlink(source) {
		return errorString(backupMissing + source)
	}
	return nil
}
