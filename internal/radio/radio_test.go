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
		{"\x1b[A\x1b[B", false},                    // arrows
		{"\x1bOA", false},                          // arrow, application mode
		{"\x1b]11;rgb:0000/0000/0000\x1b\\", false}, // a terminal's answer (OSC)
		{"\x1b]11;rgb:0000/0000/0000\x07", false},
		{"\x1b[?1u", false},           // kitty flags answer
		{"\x1b[200~hello\rworld\x1b[201~", true}, // a paste with a newline
		{"x\x1b[99;5u", false},        // ctrl+c, kitty protocol
		{"x\x1b[13u", false},          // enter, kitty protocol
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

func TestDraftSplitReads(t *testing.T) {
	var d draft
	for _, c := range []byte("\x1b]11;rgb:1/2/3\x1b\\") {
		d.feed([]byte{c})
	}
	if d.busy() {
		t.Error("an OSC answer read one byte at a time counted as typing")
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
	s := newStation(func(m string) error { typed = append(typed, m); return nil }, func() bool { return busy })
	go s.serve(ln)

	// Not linked yet: no radio to deliver through.
	if _, err := Deliver(st.Dir); err != ErrNotLinked {
		t.Fatalf("Deliver before Link: %v", err)
	}
	if err := Link(sock, st.Dir); err != nil {
		t.Fatal(err)
	}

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
	s := newStation(func(string) error { typed++; return nil }, func() bool { return false })
	go s.serve(ln)
	if err := Link(sock, st.Dir); err != nil {
		t.Fatal(err)
	}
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
