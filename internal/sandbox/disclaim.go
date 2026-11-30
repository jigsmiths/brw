package sandbox

import (
	"errors"
	"io"
	"os"
	"syscall"

	"github.com/jigsmiths/brw/internal/ui"
)

const DisclaimCommand = "__disclaim-exec"

var ErrDisclaimUnavailable = errors.New("macOS privacy permission isolation is unavailable")

const disclaimFailureExit = 1

func DisclaimMain(args []string, stderr io.Writer) int {
	err := ExecDisclaimed(args, os.Environ())
	if !errors.Is(err, ErrDisclaimUnavailable) {
		ui.Error(stderr, err)
		return disclaimFailureExit
	}
	ui.Warningf(stderr, "%s.\nContinuing with the existing sandbox restrictions.", err)
	err = syscall.Exec(args[0], args, os.Environ())
	ui.Error(stderr, err)
	return disclaimFailureExit
}
