package main

import (
	"bufio"
	"io"
	"os"

	"github.com/jigsmiths/brw/internal/debrew"
	"github.com/jigsmiths/brw/internal/sudo"
)

func (e *env) input() io.Reader {
	if e.stdin == nil {
		return os.Stdin
	}
	return e.stdin
}

// debrew is the --debug menu for a build that raises, which HOMEBREW_DISABLE_DEBREW turns off.
func (e *env) debrew() *debrew.Console {
	if !e.debug || sudo.EnvTrue("HOMEBREW_DISABLE_DEBREW") {
		return nil
	}
	return &debrew.Console{In: bufio.NewReader(e.input()), Out: e.out, Shell: debrew.InteractiveShell, Color: e.color()}
}

func keepTmpFlag(fs *flagSet) *bool {
	return fs.Bool("keep-tmp", false, "keep the temporary files of a build")
}
