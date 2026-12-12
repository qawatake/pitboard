//go:build darwin

package radio

import "testing"

func TestEchoMarks(t *testing.T) {
	msg := "[board] answer to \"radio で届いた?\": 届いた"
	marks := echoMarks(msg)
	// The input box as Claude Code draws it: cursor moves, colors, a wrap.
	screen := "\x1b[2K\x1b[1G\x1b[38;5;2m❯\x1b[39m [board] answer to \"radio\x1b[1B\x1b[3G で届いた?\": 届いた\x1b[?25h"
	got := screenText([]byte(screen))
	for _, m := range marks {
		if !contains(got, m) {
			t.Errorf("mark %q not found in %q", m, got)
		}
	}
	// A dialog redrawn after the paste: no echo.
	dialog := screenText([]byte("\x1b[2K ❯ 1. Yes\r\n   2. No\r\n Esc to cancel"))
	if contains(dialog, marks[0]) || contains(dialog, marks[1]) {
		t.Error("a dialog counted as the echo")
	}
}

func contains(s, sub string) bool { return len(sub) > 0 && len(s) >= len(sub) && indexOf(s, sub) >= 0 }

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
