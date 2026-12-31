package question

import (
	"context"
	"io"
	"os"
	"os/signal"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// pollStep is how often a waiting read looks at ctx, Ctrl+C and the deadline.
const pollStep = 100 * time.Millisecond

var readConsoleInput = windows.NewLazySystemDLL("kernel32.dll").NewProc("ReadConsoleInputW")

// keyEvent is INPUT_RECORD holding a KEY_EVENT_RECORD.
type keyEvent struct {
	eventType       uint16
	_               uint16
	keyDown         int32
	repeatCount     uint16
	virtualKeyCode  uint16
	virtualScanCode uint16
	char            uint16
	controlKeyState uint32
}

const keyEventType = 1

// readTerminal reads a line from the console f key by key, so it can stop at the deadline without
// leaving a read behind. The deadline ends with the first typed character. handled is false if f
// is not a console.
func readTerminal(ctx context.Context, f *os.File, out io.Writer, timeout time.Duration) (line string, handled bool, err error) {
	handle := windows.Handle(f.Fd())
	var mode uint32
	if windows.GetConsoleMode(handle, &mode) != nil {
		return "", false, nil
	}
	// Processed input keeps Ctrl+C a signal.
	if windows.SetConsoleMode(handle, windows.ENABLE_PROCESSED_INPUT) != nil {
		return "", false, nil
	}
	defer func() { _ = windows.SetConsoleMode(handle, mode) }()

	interrupts := make(chan os.Signal, 1)
	signal.Notify(interrupts, os.Interrupt)
	defer signal.Stop(interrupts)

	deadline := time.Now().Add(timeout)
	var typed []uint16
	for {
		select {
		case <-ctx.Done():
			return "", true, ctx.Err()
		case <-interrupts:
			return "", true, nil
		default:
		}
		event, err := windows.WaitForSingleObject(handle, uint32(pollStep.Milliseconds()))
		if err != nil {
			return "", true, err
		}
		if event != windows.WAIT_OBJECT_0 {
			if len(typed) == 0 && time.Now().After(deadline) {
				return "", true, ErrTimeout
			}
			continue
		}
		var record keyEvent
		var count uint32
		ok, _, callErr := readConsoleInput.Call(uintptr(handle), uintptr(unsafe.Pointer(&record)), 1, uintptr(unsafe.Pointer(&count)))
		if ok == 0 {
			return "", true, callErr
		}
		if count == 0 || record.eventType != keyEventType || record.keyDown == 0 || record.char == 0 {
			// Mouse, focus and size events keep the handle busy; the deadline still counts.
			if len(typed) == 0 && time.Now().After(deadline) {
				return "", true, ErrTimeout
			}
			continue
		}
		switch record.char {
		case '\r':
			_, _ = io.WriteString(out, "\r\n")
			return string(utf16.Decode(typed)) + "\n", true, nil
		case '\b':
			if len(typed) > 0 {
				typed = typed[:len(typed)-1]
				_, _ = io.WriteString(out, "\b \b")
			}
		default:
			if record.char >= ' ' {
				typed = append(typed, record.char)
				_, _ = io.WriteString(out, string(utf16.Decode([]uint16{record.char})))
			}
		}
	}
}
