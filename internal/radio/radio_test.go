package radio

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/qawatake/pitboard/internal/board"
)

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
	from := peer{inside: true}
	s := newStation(func(m string) error { typed = append(typed, m); return nil }, func(net.Conn) peer { return from })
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

	if r, err := Deliver(st.Dir); err != nil || r != ReplyOK {
		t.Fatalf("deliver: %q %v", r, err)
	}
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
	s := newStation(func(string) error { typed++; return nil }, func(net.Conn) peer { return from })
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
	s := newStation(func(string) error { return nil }, nil)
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
	s := newStation(func(string) error { return errNotTaken }, nil)
	s.handle("link "+st.Dir, peer{inside: true})
	if r := s.handle("deliver "+canonical(st.Dir), peer{}); r != ReplyRefused {
		t.Fatalf("deliver: %q", r)
	}
	if st.LastSend() != 0 {
		t.Error("a send the AI did not take was recorded")
	}
}

func TestCommandLeftUnsent(t *testing.T) {
	st := newBoard(t)
	s := newStation(func(string) error { return errCommand }, nil)
	s.handle("link "+st.Dir, peer{inside: true})
	if r := s.handle("deliver "+canonical(st.Dir), peer{}); r != ReplyCommand {
		t.Fatalf("deliver: %q", r)
	}
	if st.LastSend() != 0 {
		t.Error("a send not typed was recorded")
	}
}

func TestUnknownSenderCannotDeliver(t *testing.T) {
	st := newBoard(t)
	typed := 0
	s := newStation(func(string) error { typed++; return nil }, nil)
	s.handle("link "+st.Dir, peer{inside: true})
	if r := s.handle("deliver "+canonical(st.Dir), peer{unknown: true}); !strings.HasPrefix(r, ReplyError) || typed != 0 {
		t.Fatalf("unknown sender: %q, typed %d", r, typed)
	}
}

func TestNothingLeftUnsentIsMarkedSent(t *testing.T) {
	st := newBoard(t)
	s := newStation(func(string) error { return nil }, nil)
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
	s := newStation(func(string) error { return nil }, func(net.Conn) peer { return peer{inside: true} })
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

// TestLinkThroughFile: where a sandbox stops the AI from connecting to the
// socket (Codex), Link leaves its request beside it, and the radio answers.
func TestLinkThroughFile(t *testing.T) {
	st := newBoard(t)
	sock := filepath.Join(shortTemp(t), "r.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	if err := os.Mkdir(linkDir(sock), 0o700); err != nil {
		t.Fatal(err)
	}
	s := newStation(func(string) error { return nil }, func(net.Conn) peer { return peer{} })
	go s.serve(ln)
	var asked []int
	from := peer{}
	stop := make(chan struct{})
	defer close(stop)
	go s.watchLinks(linkDir(sock), func(pid int, _ string) peer { asked = append(asked, pid); return from }, stop)

	orig := dial
	dial = func(string, time.Duration) (net.Conn, error) {
		return nil, &net.OpError{Op: "dial", Net: "unix", Err: os.NewSyscallError("connect", syscall.EPERM)}
	}
	defer func() { dial = orig }()

	// Not the AI's: refused, and the board is not linked.
	if err := Link(sock, st.Dir); err == nil || !strings.Contains(err.Error(), "only the AI") {
		t.Fatalf("link from outside the AI: %v", err)
	}
	if Socket(st.Dir) != "" {
		t.Fatal("a refused link wrote the link file")
	}
	from = peer{inside: true}
	if err := Link(sock, st.Dir); err != nil {
		t.Fatal(err)
	}
	if len(asked) != 2 || asked[1] != os.Getpid() {
		t.Errorf("the radio checked pids %v, want this process", asked)
	}
	if Socket(st.Dir) != sock || s.board != canonical(st.Dir) {
		t.Fatalf("not linked: file %q, radio %q", Socket(st.Dir), s.board)
	}
	// The requests and replies are cleaned up.
	if ents, _ := os.ReadDir(linkDir(sock)); len(ents) != 0 {
		t.Errorf("left in the link directory: %v", ents)
	}
	// A deliver never goes through a file.
	os.WriteFile(filepath.Join(linkDir(sock), "x"+reqSuffix), []byte("deliver "+st.Dir+"\n1\n"), 0o600)
	time.Sleep(200 * time.Millisecond)
	if b, _ := os.ReadFile(filepath.Join(linkDir(sock), "x"+replySuffix)); !strings.HasPrefix(string(b), ReplyError) {
		t.Errorf("deliver through a file: %q", b)
	}
}

func TestLinkFileNeedsANewerRadio(t *testing.T) {
	st := newBoard(t)
	sock := filepath.Join(shortTemp(t), "r.sock")
	orig := dial
	dial = func(string, time.Duration) (net.Conn, error) {
		return nil, &net.OpError{Op: "dial", Net: "unix", Err: os.NewSyscallError("connect", syscall.EPERM)}
	}
	defer func() { dial = orig }()
	if err := Link(sock, st.Dir); err == nil || !strings.Contains(err.Error(), "newer pitboard") {
		t.Fatalf("link to a radio without a link directory: %v", err)
	}
}

// TestLinkThroughFileOverStaleRadio: from the sandbox, Link cannot tell
// whether the radio the board was linked to still runs; the radio tells.
func TestLinkThroughFileOverStaleRadio(t *testing.T) {
	st := newBoard(t)
	dir := shortTemp(t)
	sock := filepath.Join(dir, "r.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	os.Mkdir(linkDir(sock), 0o700)
	s := newStation(func(string) error { return nil }, func(net.Conn) peer { return peer{} })
	s.sock = sock
	stop := make(chan struct{})
	defer close(stop)
	go s.watchLinks(linkDir(sock), func(int, string) peer { return peer{inside: true} }, stop)
	orig := dial
	dial = func(p string, d time.Duration) (net.Conn, error) {
		return nil, &net.OpError{Op: "dial", Net: "unix", Err: os.NewSyscallError("connect", syscall.EPERM)}
	}
	defer func() { dial = orig }()

	// A radio killed with -9 left its socket file and the board's link.
	stale := filepath.Join(dir, "stale.sock")
	os.WriteFile(stale, nil, 0o600)
	os.WriteFile(filepath.Join(st.Dir, linkFile), []byte(stale+"\n"), 0o600)
	if err := Link(sock, st.Dir); err != nil {
		t.Fatalf("link over a radio that has ended: %v", err)
	}

	// Another radio still running: the radio refuses.
	other := filepath.Join(dir, "o.sock")
	oln, err := net.Listen("unix", other)
	if err != nil {
		t.Fatal(err)
	}
	defer oln.Close()
	os.WriteFile(filepath.Join(st.Dir, linkFile), []byte(other+"\n"), 0o600)
	if err := Link(sock, st.Dir); err == nil || !strings.Contains(err.Error(), "another radio") {
		t.Fatalf("link over a radio still running: %v", err)
	}
	if Socket(st.Dir) != other {
		t.Error("a refused link changed the board's link")
	}
}

func TestNewBoardRefusedKeepsFirstMessage(t *testing.T) {
	st := newBoard(t)
	attempts := 0
	s := newStation(func(text string) error {
		attempts++
		if !strings.Contains(text, "pitboard path") || !strings.Contains(text, "thought 1: hello") {
			t.Fatalf("missing instructions or user input: %q", text)
		}
		if attempts == 1 {
			return errNotTaken
		}
		return nil
	}, nil)
	s.board, s.fixed, s.introduce = canonical(st.Dir), true, true
	if got := s.handle("deliver "+st.Dir, peer{}); got != ReplyRefused || st.LastSend() != 0 {
		t.Fatal(got)
	}
	if got := s.handle("deliver "+st.Dir, peer{}); got != ReplyOK || attempts != 2 || s.introduce {
		t.Fatal(got)
	}
}
