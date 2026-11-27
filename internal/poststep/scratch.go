package poststep

import (
	"fmt"
	"os"
	"time"
)

// Scratch is a cask's private temporary directory for one install, upgrade or uninstall.
// It is made when first used and survives until Cleanup.
type Scratch struct {
	parent string
	token  string
	dir    string
}

const scratchDirDate = "20060102"

func NewScratch(parent, token string) *Scratch {
	return &Scratch{parent: parent, token: token}
}

// ScratchAt is a directory another process already made, such as the sandbox child's view of its parent's.
func ScratchAt(dir string) *Scratch { return &Scratch{dir: dir} }

func (s *Scratch) Dir() (string, error) {
	if s.dir != "" {
		return s.dir, nil
	}
	prefix := fmt.Sprintf("cask-%s-%s-%d-", s.token, time.Now().Format(scratchDirDate), os.Getpid())
	dir, err := os.MkdirTemp(s.parent, prefix) //fsx:allow brew's Dir.mktmpdir for Cask#temp
	if err != nil {
		return "", err
	}
	s.dir = dir
	return dir, nil
}

// Cleanup returns the directory it kept when retain is set, so the caller can say where it is.
func (s *Scratch) Cleanup(retain bool) (kept string, err error) {
	dir := s.dir
	s.dir = ""
	if dir == "" {
		return "", nil
	}
	if _, err := os.Stat(dir); err != nil {
		return "", nil
	}
	if retain {
		return dir, nil
	}
	return "", os.RemoveAll(dir) //fsx:allow brew's FileUtils.remove_entry_secure on Cask#temp
}
