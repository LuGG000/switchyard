//go:build !windows

package launcher

import "os"

// saveTerminal restores nothing: on Unix claude resets the terminal itself when
// it is asked to terminate.
func saveTerminal() func() {
	return func() {}
}

// enableEscapes reports whether f is a terminal that takes escape sequences.
func enableEscapes(f *os.File) bool {
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

// discardInput drops nothing: a claude that got SIGTERM reads its pending reports itself.
func discardInput() {}
