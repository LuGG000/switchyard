// Package question reads the answer to a question in the terminal, optionally giving up after a
// while. A read that is given up must not stay behind: it would take the keys meant for claude.
package question

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"time"
)

// ErrTimeout is returned when nobody started to answer in time.
var ErrTimeout = errors.New("no answer in time")

// Read returns the next line of in, with its newline if it has one. A positive timeout gives up
// with ErrTimeout; it only applies to a terminal and, for tests, to other readers that are not files.
func Read(ctx context.Context, in io.Reader, out io.Writer, timeout time.Duration) (string, error) {
	if f, ok := in.(*os.File); ok && timeout > 0 {
		if line, handled, err := readTerminal(ctx, f, out, timeout); handled {
			return line, err
		}
		timeout = 0
	}
	type result struct {
		line string
		err  error
	}
	done := make(chan result, 1)
	go func() {
		line, err := readLine(in)
		done <- result{line, err}
	}()
	var expired <-chan time.Time
	if timeout > 0 {
		expired = time.After(timeout)
	}
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case <-expired:
		return "", ErrTimeout
	case r := <-done:
		return r.line, r.err
	}
}

// readLine reads up to and including the next newline, one byte at a time so that nothing after it
// is taken from in.
func readLine(in io.Reader) (string, error) {
	var line strings.Builder
	b := make([]byte, 1)
	for {
		n, err := in.Read(b)
		if n > 0 {
			line.WriteByte(b[0])
			if b[0] == '\n' {
				return line.String(), nil
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				err = nil
			}
			return line.String(), err
		}
	}
}
