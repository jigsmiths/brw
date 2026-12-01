package main

import (
	"fmt"
	"io"
	"os"
	"syscall"
	"unsafe"

	"github.com/jigsmiths/brw/internal/debrew"
)

const (
	keyEscape    = 0x1b
	keyInterrupt = 0x03
	keyEndOfFile = 0x04
)

// confirmUpgrade follows brew's Ask.confirm?: without a terminal it goes ahead unasked, and a no exits 1.
func (e *env) confirmUpgrade() error {
	proceed := true
	switch {
	case e.confirm != nil:
		proceed = e.confirm("upgrade")
	case e.tty && isTerminal(os.Stdin):
		_, _ = fmt.Fprintln(e.out, "==> Do you want to proceed with the upgrade? [y/n]")
		proceed = withRawInput(os.Stdin, func() bool { return readConfirmation(os.Stdin, e.out) })
	}
	if !proceed {
		return debrew.ExitError{Code: 1}
	}
	return nil
}

func readConfirmation(in io.Reader, out io.Writer) bool {
	var key [1]byte
	for {
		if _, err := io.ReadFull(in, key[:]); err != nil {
			return false
		}
		switch key[0] {
		case 'y', 'Y':
			return true
		case 'n', 'N', keyEscape, keyInterrupt, keyEndOfFile:
			return false
		}
		_, _ = fmt.Fprintln(out, "Invalid input. Please press 'y' to proceed, or 'n' to abort.")
	}
}

func withRawInput(f *os.File, fn func() bool) bool {
	fd := f.Fd()
	var saved syscall.Termios
	if termios(fd, getTermios, &saved) != nil {
		return fn()
	}
	raw := saved
	raw.Lflag &^= syscall.ICANON | syscall.ECHO | syscall.ISIG | syscall.IEXTEN
	raw.Cc[syscall.VMIN], raw.Cc[syscall.VTIME] = 1, 0
	if termios(fd, setTermios, &raw) != nil {
		return fn()
	}
	defer func() { _ = termios(fd, setTermios, &saved) }()
	return fn()
}

func termios(fd uintptr, request uintptr, t *syscall.Termios) error {
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, request, uintptr(unsafe.Pointer(t))); errno != 0 {
		return errno
	}
	return nil
}
