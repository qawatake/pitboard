// Package radio delivers what the person sends on a board into the chat of
// one AI session, as the person's own message.
//
// 'pitboard radio -- COMMAND' runs the AI (COMMAND) in a pseudo-terminal
// it holds, passing the person's keys and the AI's screen through as they
// are. It listens on a Unix socket, named to the AI in $PITBOARD_RADIO.
// When the AI runs a pitboard command inside it, the command links its
// board to the radio (Link). When the person sends on that board, from the
// terminal viewer or the browser, the sender asks the radio to deliver
// (Deliver): the radio reads what was sent from the board itself and types
// it into the AI's input box, then Enter.
//
// The socket carries no text: a request names a board, never what to
// type. What can be typed is what the person sent on a board linked to
// this radio, and nothing else.
package radio

import (
	"bufio"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/qawatake/pitboard/internal/board"
)

// Env names the radio's socket to the AI it runs (and so to every
// pitboard command the AI runs).
const Env = "PITBOARD_RADIO"

// linkFile, in a board's directory, holds the socket of the radio the
// board is linked to.
const linkFile = "radio"

// Replies to a deliver request, the first word of the line.
const (
	ReplyOK      = "ok"      // typed into the AI's chat (or only hide / unhide: recorded)
	ReplyHeld    = "held"    // the person is typing to the AI; delivered once the input box is free
	ReplyNothing = "nothing" // nothing to send
	ReplyError   = "error"   // the rest of the line says why
)

// Timeout bounds one request on the socket.
var Timeout = 5 * time.Second

// SocketDir is where the radios' sockets are: a directory only this user
// can enter.
func SocketDir() (string, error) {
	d := filepath.Join(os.TempDir(), fmt.Sprintf("pitboard-radio-%d", os.Getuid()))
	if err := os.MkdirAll(d, 0o700); err != nil {
		return "", err
	}
	fi, err := os.Lstat(d)
	if err != nil {
		return "", err
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !fi.IsDir() || !ok || int(st.Uid) != os.Getuid() {
		return "", fmt.Errorf("radio: %s is not this user's directory", d)
	}
	if fi.Mode().Perm() != 0o700 {
		if err := os.Chmod(d, 0o700); err != nil {
			return "", err
		}
	}
	return d, nil
}

// Socket is the socket of the radio the board in dir is linked to, or ""
// when it is linked to none.
func Socket(dir string) string {
	b, err := os.ReadFile(filepath.Join(dir, linkFile))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// Link links the board in dir to the radio whose socket is sock (from
// $PITBOARD_RADIO): the radio then delivers what is sent on it. Called by
// the pitboard commands the AI runs; failing, it changes nothing.
func Link(sock, dir string) error {
	reply, err := request(sock, "link "+dir)
	if err != nil {
		return err
	}
	if reply != ReplyOK {
		return errors.New(reply)
	}
	if Socket(dir) == sock {
		return nil
	}
	return os.WriteFile(filepath.Join(dir, linkFile), []byte(sock+"\n"), 0o600)
}

// Deliver asks the radio the board in dir is linked to to deliver what
// was sent on it. The reply is one of the Reply words, then for an error
// why. err: no radio could be reached (none linked, or it has ended).
func Deliver(dir string) (reply string, err error) {
	sock := Socket(dir)
	if sock == "" {
		return "", ErrNotLinked
	}
	reply, err = request(sock, "deliver "+dir)
	if err != nil && (errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ECONNREFUSED)) {
		// The radio has ended: forget it, so that later sends do not try.
		os.Remove(filepath.Join(dir, linkFile))
	}
	return reply, err
}

// ErrNotLinked: the board is linked to no radio.
var ErrNotLinked = errors.New("radio: not linked")

func request(sock, line string) (string, error) {
	c, err := net.DialTimeout("unix", sock, Timeout)
	if err != nil {
		return "", err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(Timeout))
	if _, err := fmt.Fprintln(c, line); err != nil {
		return "", err
	}
	reply, err := bufio.NewReader(c).ReadString('\n')
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(reply), nil
}

// station is the radio's side: the board linked to it and how to type
// into the AI's terminal.
type station struct {
	// typeIn types one line into the AI's input box and presses Enter.
	typeIn func(msg string) error
	// busy says whether the person has a draft in the AI's input box.
	busy func() bool
	// who says where a request comes from (see peer).
	who func(c net.Conn) peer

	mu      sync.Mutex
	board   string // the board linked: the latest link wins
	pending bool   // held: deliver once the input box is free
}

// peer is where a request on the socket comes from, as the process tree
// tells it.
type peer struct {
	// inside: a process the AI started (the AI's own commands, its
	// subagents). Only these may link a board; none may deliver, or the AI
	// could have its own words typed in as the person's.
	inside bool
	// nested: inside, but under another agent the AI started (claude -p
	// from its shell): its board is not this AI's.
	nested bool
}

func newStation(typeIn func(string) error, busy func() bool, who func(net.Conn) peer) *station {
	return &station{typeIn: typeIn, busy: busy, who: who}
}

// serve answers requests on ln until it is closed.
func (s *station) serve(ln net.Listener) {
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		go func() {
			defer c.Close()
			c.SetDeadline(time.Now().Add(Timeout))
			line, err := bufio.NewReader(c).ReadString('\n')
			if err != nil {
				return
			}
			fmt.Fprintln(c, s.handle(strings.TrimSpace(line), s.who(c)))
		}()
	}
}

func (s *station) handle(line string, from peer) string {
	op, dir, _ := strings.Cut(line, " ")
	if !filepath.IsAbs(dir) || filepath.Base(filepath.Dir(dir)) != ".pitboard" {
		return ReplyError + " not a board directory"
	}
	dir = filepath.Clean(dir)
	switch op {
	case "link":
		if !from.inside {
			return ReplyError + " only the AI this radio runs can link a board"
		}
		if from.nested {
			return ReplyError + " an agent started by the AI cannot link its board here"
		}
		s.mu.Lock()
		if s.board != dir {
			s.board, s.pending = dir, false
		}
		s.mu.Unlock()
		return ReplyOK
	case "deliver":
		if from.inside {
			return ReplyError + " the AI cannot send to itself"
		}
		return s.deliver(dir)
	}
	return ReplyError + " unknown request"
}

// storeOf is the board whose directory is dir (BASE/.pitboard/SESSION).
func storeOf(dir string) *board.Store {
	return board.Open(filepath.Dir(filepath.Dir(dir)), filepath.Base(dir))
}

// deliver types what was sent on the board in dir into the AI's chat and
// records it as sent and delivered; or, while the person has a draft in
// the input box, holds it until the box is free (retry).
func (s *station) deliver(dir string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.board != dir {
		return ReplyError + " " + MovedOn
	}
	st := storeOf(dir)
	typed := st.Preview()
	if len(typed.Events) == 0 {
		s.pending = false
		return ReplyNothing
	}
	if !typed.NeedsAI || len(typed.Lines) == 0 {
		// Only hide / unhide: nothing to wake the AI for.
		s.pending = false
		if _, err := st.Append(board.Event{Op: "send", T: board.SendTime()}); err != nil {
			return ReplyError + " " + oneLine(err.Error())
		}
		return ReplyOK
	}
	if s.busy() {
		s.pending = true
		return ReplyHeld
	}
	s.pending = false
	if err := s.typeIn(board.TypedLine(st, typed)); err != nil {
		return ReplyError + " " + oneLine(err.Error())
	}
	if _, err := st.SendTyped(board.SendTime(), typed); err != nil {
		return ReplyError + " typed, but not recorded: " + oneLine(err.Error())
	}
	return ReplyOK
}

// MovedOn: the radio's AI has linked another board since (a /clear, a new
// session in the same terminal).
const MovedOn = "the AI in this radio has moved on to another board"

// retry delivers what was held, now that the input box may be free.
func (s *station) retry() {
	s.mu.Lock()
	dir, pending := s.board, s.pending
	s.mu.Unlock()
	if pending {
		s.deliver(dir)
	}
}

func oneLine(s string) string { return strings.ReplaceAll(s, "\n", " ") }
