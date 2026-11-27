package poststep

import "syscall"

const (
	niceIncrement = 10 // what nice(1) adds without -n
	maxNice       = 19
)

var (
	priorityOfSelf    = func() (int, error) { return syscall.Getpriority(syscall.PRIO_PROCESS, 0) }
	setPriorityOfSelf = func(priority int) error { return syscall.Setpriority(syscall.PRIO_PROCESS, 0, priority) }
)

// niceSelf is the `nice` brew runs the sandboxed process under.
func niceSelf() {
	current, err := priorityOfSelf()
	if err != nil {
		return
	}
	_ = setPriorityOfSelf(min(current+niceIncrement, maxNice))
}
