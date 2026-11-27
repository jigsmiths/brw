//go:build !darwin

package poststep

// niceSelf does nothing where the sandboxed child does not run.
func niceSelf() {}
