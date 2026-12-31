package launcher

import (
	"io"
	"os"
	"time"
)

// terminalReset undoes what claude turns on in a terminal: synchronized output, the alternate
// screen, mouse tracking, focus and color scheme reports, bracketed paste, the extended keyboard
// modes and a hidden cursor. Every part does nothing where the mode is already off. The keyboard
// stack is popped on both screens, and the cursor is saved before leaving the alternate screen so
// that leaving it without being on it keeps the cursor where it is.
const terminalReset = "\x1b[?2026l\x1b[<u\x1b7\x1b[?1049l" +
	"\x1b[<u\x1b[>4;0m" +
	"\x1b[?1000l\x1b[?1002l\x1b[?1003l\x1b[?1006l\x1b[?1004l\x1b[?2004l\x1b[?2031l" +
	"\x1b[0m\x1b[?25h"

// inputSettle is how long reports the terminal already sent get to arrive before they are dropped.
const inputSettle = 100 * time.Millisecond

// resetTerminal cleans up after a claude that was ended from outside and could not do it itself.
// Without it the next claude starts in a garbled terminal.
func resetTerminal(out io.Writer) {
	f, ok := out.(*os.File)
	if !ok || !enableEscapes(f) {
		return
	}
	_, _ = io.WriteString(f, terminalReset)
	time.Sleep(inputSettle)
	discardInput()
}
