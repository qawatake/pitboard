//go:build darwin

package radio

import (
	"io"
	"os"
	"testing"
	"time"
)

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

func TestTypeInAfterDraft(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	tm := &term{master: w}
	// The AI shows back what is pasted.
	go func() {
		for i := 0; i < 500; i++ {
			tm.mu.Lock()
			if tm.echo != nil {
				tm.echo.WriteString("pine [board] x")
				tm.mu.Unlock()
				return
			}
			tm.mu.Unlock()
			time.Sleep(time.Millisecond)
		}
	}()
	tm.lead.feed([]byte("pine"))
	if err := tm.typeIn("[board] x"); err != nil {
		t.Fatal(err)
	}
	w.Close()
	out, _ := io.ReadAll(r)
	if string(out) != " [board] x\r" {
		t.Fatalf("typed %q, want a space apart from the draft, then Enter", out)
	}
	// Our Enter emptied the box: a / typed next starts a command.
	tm.lead.feed([]byte("/help "))
	if !tm.lead.command() {
		t.Fatal("/ after the radio's Enter not taken as the first character")
	}
	if err := tm.typeIn("[board] y"); err != errCommand {
		t.Fatalf("typeIn with /help in the box: %v, want errCommand", err)
	}
}
