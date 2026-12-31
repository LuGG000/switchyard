//go:build !windows

package question

import (
	"context"
	"errors"
	"io"
	"os"
	"time"

	"golang.org/x/sys/unix"
)

// pollStep is how often a waiting read looks at ctx.
const pollStep = 100 * time.Millisecond

// readTerminal waits until f has a line to read. handled is false if f is not a terminal.
func readTerminal(ctx context.Context, f *os.File, _ io.Writer, timeout time.Duration) (line string, handled bool, err error) {
	info, err := f.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return "", false, nil
	}
	deadline := time.Now().Add(timeout)
	fds := []unix.PollFd{{Fd: int32(f.Fd()), Events: unix.POLLIN}}
	for {
		if ctx.Err() != nil {
			return "", true, ctx.Err()
		}
		n, err := unix.Poll(fds, int(pollStep.Milliseconds()))
		if err != nil && !errors.Is(err, unix.EINTR) {
			return "", false, nil
		}
		if n > 0 {
			line, err = readLine(f)
			return line, true, err
		}
		if time.Now().After(deadline) {
			return "", true, ErrTimeout
		}
	}
}
