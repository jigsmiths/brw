package machoedit

import (
	"errors"
	"fmt"
)

// The classes of failure, as ruby-macho's exception hierarchy has them.
var (
	ErrNotMachO    = errors.New("not a Mach-O file")
	ErrMachO       = errors.New("Mach-O error") //nolint:staticcheck // names ruby-macho's MachOError
	ErrHeaderPad   = errors.New("not enough room in the Mach-O header")
	ErrModify      = errors.New("Mach-O modification error")
	ErrNotFound    = errors.New("not found in the Mach-O file")
	ErrExists      = errors.New("already in the Mach-O file")
	ErrCodeSigning = errors.New("Mach-O code signing error") //nolint:staticcheck // names ruby-macho's CodeSigningError
)

// Error carries ruby-macho's message text and its class.
type Error struct {
	kind error
	msg  string
}

func (e *Error) Error() string { return e.msg }

func (e *Error) Is(target error) bool { return target == e.kind }

func newError(kind error, format string, args ...any) *Error {
	return &Error{kind: kind, msg: fmt.Sprintf(format, args...)}
}

func notMachO(format string, args ...any) *Error { return newError(ErrNotMachO, format, args...) }

func machoError(format string, args ...any) *Error { return newError(ErrMachO, format, args...) }

func headerPad(name string) *Error {
	return newError(ErrHeaderPad, "Updated load commands do not fit in the header of %s. %s needs to be relinked, possibly with -headerpad or -headerpad_max_install_names", name, name)
}

func signingError(format string, args ...any) *Error {
	return newError(ErrCodeSigning, format, args...)
}

// recoverable errors are the ones a non-strict edit of a universal file skips
// in a slice, as ruby-macho's RecoverableModificationError.
type recoverable struct{ err *Error }

func notFound(format string, args ...any) error {
	return recoverable{newError(ErrNotFound, format, args...)}
}

func exists(format string, args ...any) error {
	return recoverable{newError(ErrExists, format, args...)}
}

func (r recoverable) Error() string { return r.err.msg }

func (r recoverable) Unwrap() error { return r.err }

func (r recoverable) withSlice(i int) error {
	return recoverable{&Error{kind: r.err.kind, msg: fmt.Sprintf("While modifying Mach-O slice %d: %s", i, r.err.msg)}}
}
