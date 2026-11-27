package install

import (
	"github.com/jigsmiths/brw/internal/debrew"
	"github.com/jigsmiths/brw/internal/rb"
)

// debrewRaise offers the exceptions of a build to the debugging menu; nil without one.
func (in *Installer) debrewRaise() func(rb.Raise) (rb.RaiseDecision, error) {
	if in.Debrew == nil {
		return nil
	}
	return func(r rb.Raise) (rb.RaiseDecision, error) {
		decision, err := in.Debrew.Debug(&debrew.Exception{Class: r.Class, Message: r.Message, Backtrace: r.Backtrace})
		if err != nil || decision != debrew.Ignore {
			return rb.RaiseIt, err
		}
		return rb.IgnoreIt, nil
	}
}
