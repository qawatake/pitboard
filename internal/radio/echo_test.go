//go:build darwin

package radio

import (
	"bytes"
	"io"
	"os"
	"strings"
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

func TestEchoedFolded(t *testing.T) {
	for _, screen := range []string{
		"\x1b[20;3H\x1b[38;5;6;49m[Pasted Content 1483 chars]\x1b[24;3H", // Codex
		"\x1b[2K❯ [Pasted text #1 +12 lines]",                            // Claude Code
	} {
		tm := &term{echo: bytes.NewBufferString(screen)}
		if !tm.echoed([]string{"[board]", "LONGEND"}, 1484, 0) {
			t.Errorf("a long paste folded as %q not taken for the echo", screen)
		}
	}
	// A dialog redraws the person's own long paste, folded before: not
	// the board's line.
	tm := &term{echo: bytes.NewBufferString("\x1b[2K 1. Yes [Pasted Content 3020 chars]")}
	if tm.echoed([]string{"[board]", "LONGEND"}, 1484, 0) {
		t.Error("another paste's fold taken for the echo")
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

func TestAgentOf(t *testing.T) {
	for _, tc := range []struct {
		argv []string
		want string
	}{
		{[]string{"codex", "--no-daemon"}, "codex"},
		{[]string{"/opt/bin/codex", "resume", "--last"}, "codex"},
		{[]string{"npx", "@openai/codex"}, "codex"},
		{[]string{"claude", "-r", "x"}, "claude"},
		{[]string{"sh", "-c", "cat"}, ""},
	} {
		if got := agentOf(tc.argv); got != tc.want {
			t.Errorf("agentOf(%q) = %q, want %q", tc.argv, got, tc.want)
		}
	}
}

func TestAgentsIn(t *testing.T) {
	sh, native := func(n string) proc { return proc{name: n} }, func(n string) proc { return proc{name: n} }
	script := func(n string) proc { return proc{name: n, script: true} }
	for _, tc := range []struct {
		progs []proc
		want  int
	}{
		{[]proc{sh("zsh"), native("codex")}, 1},
		{[]proc{sh("zsh"), native("codex"), script("codex")}, 1},               // npm's codex runs the native one
		{[]proc{native("codex"), native("codex")}, 2},                          // codex exec run straight by the AI
		{[]proc{sh("zsh"), script("codex"), native("codex")}, 2},               // npm's codex run straight by the AI
		{[]proc{sh("zsh"), native("codex"), sh("zsh"), native("codex")}, 2},    // codex started from the AI's shell
		{[]proc{sh("bash"), script("claude"), sh("zsh"), script("claude")}, 2}, // claude -p from the AI's shell
		{[]proc{sh("bash"), script("claude"), sh("npx")}, 1},
	} {
		if got := agentsIn(tc.progs); got != tc.want {
			t.Errorf("agentsIn(%v) = %d, want %d", tc.progs, got, tc.want)
		}
	}
}

func TestIsLinkCommand(t *testing.T) {
	for _, tc := range []struct {
		cmd  string
		want bool
	}{
		{"pitboard -s 01a26b4f link", true},
		{"/opt/bin/pitboard link -s 01a26b4f", true},
		{"pitboard -s=01a26b4f link", true},
		{"pitboard link", true}, // the session from $PITBOARD_SESSION
		{"pitboard -s 01a26b4f-c347-7a9e link", true},
		{"pitboard -s ffff0000 link", false}, // another board's link
		{"pitboard -s 01a26b4f path", false},
		{"sh -c pitboard link", false},
	} {
		if got := isLinkCommand(strings.Fields(tc.cmd), "01a26b4f"); got != tc.want {
			t.Errorf("isLinkCommand(%q) = %v, want %v", tc.cmd, got, tc.want)
		}
	}
}

func TestNewBoardBeforeTUIReady(t *testing.T) {
	tm := newTerm(nil, []string{"sh", "-c", "sleep 3; exec codex --no-daemon"}, true)
	if err := tm.typeIn("[board] hello"); err != errNotTaken {
		t.Fatalf("unexpected error %v", err)
	}
}
