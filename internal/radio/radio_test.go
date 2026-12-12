package radio

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/qawatake/pitboard/internal/board"
)

func TestDraft(t *testing.T) {
	for _, tc := range []struct {
		in   string
		busy bool
	}{
		{"", false},
		{"abc", true},
		{"abc\r", false},
		{"ab\x7f\x7f", false},
		{"ab\x03", false},
		{"ab\x15", false},
		{"\x1b[C\x1b[D", false}, // arrows
		{"\x1bOA", false},       // arrow, application mode
		{"\x1b]11;rgb:0000/0000/0000\x1b\\", false}, // a terminal's answer (OSC)
		{"\x1b]11;rgb:0000/0000/0000\x07", false},
		{"\x1b[?1u", false},                      // kitty flags answer
		{"\x1b[200~hello\rworld\x1b[201~", true}, // a paste with a newline
		{"x\x1b[99;5u", false},                   // ctrl+c, kitty protocol
		{"x\x1b[13u", false},                     // enter, kitty protocol
		{"あ", true},
		{"あ\x7f", false},
	} {
		var d draft
		d.feed([]byte(tc.in))
		if d.busy() != tc.busy {
			t.Errorf("%q: busy %v, want %v", tc.in, d.busy(), tc.busy)
		}
	}
}

func TestDraftKeys(t *testing.T) {
	for _, tc := range []struct {
		reads []string
		busy  bool
	}{
		// A lone Esc (interrupting the AI), then typing: typing counts.
		{[]string{"\x1b", "P", "lease"}, true},
		{[]string{"\x1b", "Please\r"}, false},
		// Esc Esc empties the box.
		{[]string{"abc", "\x1b", "\x1b"}, false},
		// ↑ may recall an earlier message.
		{[]string{"\x1b[A"}, true},
		{[]string{"\x1b[A", "\r"}, false},
	} {
		var d draft
		for _, r := range tc.reads {
			d.feed([]byte(r))
		}
		if d.busy() != tc.busy {
			t.Errorf("%q: busy %v, want %v", tc.reads, d.busy(), tc.busy)
		}
	}
}

// newBoard makes a board with one thought, not sent yet.
func newBoard(t *testing.T) *board.Store {
	t.Helper()
	base := t.TempDir()
	st := board.Open(base, "abcd1234")
	if err := os.MkdirAll(st.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(st.ReportPath(), []byte("<Title>t</Title>\n"), 0o644)
	if _, err := st.Append(board.Event{Op: "thought", Text: "hello"}); err != nil {
		t.Fatal(err)
	}
	return st
}

func TestLinkAndDeliver(t *testing.T) {
	st := newBoard(t)
	sock := filepath.Join(shortTemp(t), "r.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	var typed []string
	busy := false
	from := peer{inside: true}
	s := newStation(func(m string) error { typed = append(typed, m); return nil }, func() bool { return busy }, func(net.Conn) peer { return from })
	go s.serve(ln)

	// Not linked yet: no radio to deliver through.
	if _, err := Deliver(st.Dir); err != ErrNotLinked {
		t.Fatalf("Deliver before Link: %v", err)
	}
	if err := Link(sock, st.Dir); err != nil {
		t.Fatal(err)
	}
	// The AI itself cannot have its board's sends typed in.
	if r, _ := Deliver(st.Dir); r != ReplyError+" the AI cannot send to itself" {
		t.Fatalf("deliver from inside: %q", r)
	}
	from = peer{}

	busy = true
	if r, err := Deliver(st.Dir); err != nil || r != ReplyHeld {
		t.Fatalf("with a draft: %q %v, want held", r, err)
	}
	if len(typed) != 0 {
		t.Fatalf("typed while the person had a draft: %q", typed)
	}
	busy = false
	s.retry()
	if len(typed) != 1 || !strings.HasPrefix(typed[0], "[board]") || !strings.Contains(typed[0], "hello") {
		t.Fatalf("typed %q", typed)
	}
	if st.LastSend() == 0 || st.Seen() < st.LastSend() {
		t.Fatalf("not recorded as sent and delivered (last send %d, seen %d)", st.LastSend(), st.Seen())
	}
	if r, _ := Deliver(st.Dir); r != ReplyNothing {
		t.Fatalf("again: %q, want nothing", r)
	}
}

func TestUnlinkedBoardRefused(t *testing.T) {
	st := newBoard(t)
	other := newBoard(t)
	sock := filepath.Join(shortTemp(t), "r.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	typed := 0
	from := peer{inside: true}
	s := newStation(func(string) error { typed++; return nil }, func() bool { return false }, func(net.Conn) peer { return from })
	go s.serve(ln)
	if err := Link(sock, st.Dir); err != nil {
		t.Fatal(err)
	}
	from = peer{}
	// Someone writes the other board's link file by hand: the radio still
	// takes only the boards its AI linked.
	os.WriteFile(filepath.Join(other.Dir, linkFile), []byte(sock+"\n"), 0o600)
	if r, _ := Deliver(other.Dir); !strings.HasPrefix(r, ReplyError) || typed != 0 {
		t.Fatalf("unlinked board: %q, typed %d", r, typed)
	}
	if r, _ := request(sock, "deliver relative/.pitboard/x"); !strings.HasPrefix(r, ReplyError) {
		t.Fatalf("relative dir: %q", r)
	}
}

// shortTemp is a directory with a short path: a Unix socket's path is
// limited to about 100 bytes, and t.TempDir's can be longer.
func shortTemp(t *testing.T) string {
	d, err := os.MkdirTemp("/tmp", "pbr")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(d) })
	return d
}

func TestLinkRules(t *testing.T) {
	a, b := newBoard(t), newBoard(t)
	s := newStation(func(string) error { return nil }, func() bool { return false }, nil)
	if r := s.handle("link "+a.Dir, peer{}); !strings.HasPrefix(r, ReplyError) {
		t.Errorf("link from outside the AI: %q", r)
	}
	if r := s.handle("link "+a.Dir, peer{inside: true, nested: true}); !strings.HasPrefix(r, ReplyError) {
		t.Errorf("link from a nested agent: %q", r)
	}
	if r := s.handle("link "+a.Dir, peer{inside: true}); r != ReplyOK {
		t.Fatalf("link: %q", r)
	}
	// A new board (after /clear) takes the radio over: the old one gets told.
	if r := s.handle("link "+b.Dir, peer{inside: true}); r != ReplyOK {
		t.Fatalf("link b: %q", r)
	}
	if r := s.handle("deliver "+a.Dir, peer{}); r != ReplyError+" "+MovedOn {
		t.Errorf("deliver to the old board: %q", r)
	}
}

func TestStaleLinkForgotten(t *testing.T) {
	st := newBoard(t)
	sock := filepath.Join(shortTemp(t), "gone.sock")
	os.WriteFile(filepath.Join(st.Dir, linkFile), []byte(sock+"\n"), 0o600)
	if _, err := Deliver(st.Dir); err == nil {
		t.Fatal("delivered through no radio")
	}
	if Socket(st.Dir) != "" {
		t.Error("the link to a radio that has ended stayed")
	}
}

func TestRefusedLeavesUnsent(t *testing.T) {
	st := newBoard(t)
	s := newStation(func(string) error { return errNotTaken }, func() bool { return false }, nil)
	s.handle("link "+st.Dir, peer{inside: true})
	if r := s.handle("deliver "+canonical(st.Dir), peer{}); r != ReplyRefused {
		t.Fatalf("deliver: %q", r)
	}
	if st.LastSend() != 0 {
		t.Error("a send the AI did not take was recorded")
	}
}

func TestDraftNewlines(t *testing.T) {
	for _, tc := range []struct {
		in   string
		busy bool
	}{
		{"fix\n", true},   // ctrl+j: a new line, still a draft
		{"fix\\\r", true}, // backslash, Enter: a new line
		{"fix\\\rmore\r", false},
		{"\x1b[200~a\\\x1b[201~\r", false}, // a pasted backslash does not hold the Enter
	} {
		var d draft
		d.feed([]byte(tc.in))
		if d.busy() != tc.busy {
			t.Errorf("%q: busy %v, want %v", tc.in, d.busy(), tc.busy)
		}
	}
}

func TestUnknownSenderCannotDeliver(t *testing.T) {
	st := newBoard(t)
	typed := 0
	s := newStation(func(string) error { typed++; return nil }, func() bool { return false }, nil)
	s.handle("link "+st.Dir, peer{inside: true})
	if r := s.handle("deliver "+canonical(st.Dir), peer{unknown: true}); !strings.HasPrefix(r, ReplyError) || typed != 0 {
		t.Fatalf("unknown sender: %q, typed %d", r, typed)
	}
}

func TestBusyAtPasteIsHeld(t *testing.T) {
	st := newBoard(t)
	s := newStation(func(string) error { return errBusy }, func() bool { return false }, nil)
	s.handle("link "+st.Dir, peer{inside: true})
	if r := s.handle("deliver "+canonical(st.Dir), peer{}); r != ReplyHeld || !s.pending {
		t.Fatalf("busy at paste: %q pending %v", r, s.pending)
	}
	if st.LastSend() != 0 {
		t.Error("recorded a send that was not typed")
	}
}

func TestNothingLeftUnsentIsMarkedSent(t *testing.T) {
	st := newBoard(t)
	s := newStation(func(string) error { return nil }, func() bool { return false }, nil)
	s.handle("link "+st.Dir, peer{inside: true})
	s.handle("deliver "+canonical(st.Dir), peer{}) // sends the thought
	// An answer and its undo: nothing to deliver, yet unsent.
	a, _ := st.Append(board.Event{Op: "react", ID: "q", Value: "a"})
	st.Append(board.Event{Op: "undo", Undo: a.N})
	if r := s.handle("deliver "+canonical(st.Dir), peer{}); r != ReplyNothing {
		t.Fatalf("deliver: %q", r)
	}
	evs := st.Events()
	if evs[len(evs)-1].Op != "send" {
		t.Error("the cancelled-out events stay unsent")
	}
}

func TestFailedLinkChangesNothing(t *testing.T) {
	a := newBoard(t)
	s := newStation(func(string) error { return nil }, func() bool { return false }, func(net.Conn) peer { return peer{inside: true} })
	sock := filepath.Join(shortTemp(t), "r.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go s.serve(ln)
	if err := Link(sock, a.Dir); err != nil {
		t.Fatal(err)
	}
	if err := Link(sock, filepath.Join(filepath.Dir(a.Dir), "missing")); err == nil {
		t.Fatal("linked a board that does not exist")
	}
	if s.board != canonical(a.Dir) {
		t.Errorf("a failed link moved the radio to %q", s.board)
	}
}
