package sandbox

import (
	"io"
	"os"
	"syscall"
)

const (
	inputChunk   = 4096
	fdSetWordBit = 32 // bits in one word of a darwin fd_set
)

func addToSet(set *syscall.FdSet, fd int) {
	set.Bits[fd/fdSetWordBit] |= 1 << (uint(fd) % fdSetWordBit)
}

func inSet(set *syscall.FdSet, fd int) bool {
	return set.Bits[fd/fdSetWordBit]&(1<<(uint(fd)%fdSetWordBit)) != 0
}

// copyInput sends in to the child's terminal until stop, which, unlike a copy stuck in a read of a terminal,
// leaves the next thing typed for whoever reads in after the child.
func copyInput(controller io.Writer, in io.Reader) (stop func()) {
	file, isFile := in.(*os.File)
	if !isFile {
		go func() { _, _ = io.Copy(controller, in) }()
		return func() {}
	}
	wakeRead, wakeWrite, err := os.Pipe()
	if err != nil {
		return func() {}
	}
	fd, wake := int(file.Fd()), int(wakeRead.Fd())
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		buf := make([]byte, inputChunk)
		for {
			var ready syscall.FdSet
			addToSet(&ready, fd)
			addToSet(&ready, wake)
			if err := syscall.Select(max(fd, wake)+1, &ready, nil, nil, nil); err != nil {
				if err == syscall.EINTR {
					continue
				}
				return
			}
			if inSet(&ready, wake) {
				return
			}
			n, err := syscall.Read(fd, buf)
			if n <= 0 || err != nil {
				return
			}
			if _, err := controller.Write(buf[:n]); err != nil {
				return
			}
		}
	}()
	return func() {
		_ = wakeWrite.Close()
		<-finished
		_ = wakeRead.Close()
	}
}
