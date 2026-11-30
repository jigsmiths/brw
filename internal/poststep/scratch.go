package poststep

import (
	"fmt"
	"os"
	"time"
)

type Scratch struct {
	parent string
	token  string
	dir    string
}

const scratchDirDate = "20060102"

func NewScratch(parent, token string) *Scratch {
	return &Scratch{parent: parent, token: token}
}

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
