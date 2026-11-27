package rb

import "fmt"

// Raise is an exception the formula's code raises, offered to InstallEnv.OnRaise before it unwinds.
type Raise struct {
	Class     string
	Message   string
	Backtrace []string
}

type RaiseDecision int

const (
	RaiseIt RaiseDecision = iota + 1
	IgnoreIt
)

const (
	buildErrorClass   = "BuildError"
	runtimeErrorClass = "RuntimeError"
)

// raise is Kernel#raise inside the install: with a hook, the hook may have the code go on after the raise.
func (b *builder) raise(class, format string, args ...any) {
	err := fmt.Errorf(format, args...)
	if b.env.OnRaise == nil {
		panic(buildFailure{err})
	}
	decision, replacement := b.env.OnRaise(Raise{
		Class: class, Message: err.Error(), Backtrace: []string{fmt.Sprintf("%s:in '%s'", b.env.Location, b.method)},
	})
	if replacement != nil {
		panic(buildFailure{replacement})
	}
	if decision != IgnoreIt {
		panic(buildFailure{err})
	}
}
