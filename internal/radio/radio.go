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
	ReplyRefused = "refused" // the AI did not take the text (a dialog, a menu): not sent
	ReplyError   = "error"   // the rest of the line says why
	// ReplyTypedUnrecorded: typed into the AI's chat, but the send could
	// not be recorded. It must not be delivered another way.
	ReplyTypedUnrecorded = "typed-unrecorded"
)

// Timeout bounds one request on the socket.
var Timeout = 5 * time.Second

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
	// Checked before asking: a link that fails changes nothing.
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return fmt.Errorf("radio: no board at %s", dir)
	}
	old := Socket(dir)
	if old != "" && old != sock && alive(old) {
		// The board is another AI's, linked through its own radio.
		return errors.New("radio: the board is linked to another radio")
	}
	reply, err := request(sock, "link "+dir)
	if err != nil {
		return err
	}
	if reply != ReplyOK {
		return errors.New(reply)
	}
	if old == sock {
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
	if errors.Is(err, ErrNoAnswer) {
		return "", err
	}
	if err != nil && (errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ECONNREFUSED)) {
		// The radio has ended: forget it, so that later sends do not try.
		os.Remove(filepath.Join(dir, linkFile))
	}
	return reply, err
}

// alive says whether a radio listens on sock.
func alive(sock string) bool {
	c, err := net.DialTimeout("unix", sock, time.Second)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// ErrNotLinked: the board is linked to no radio.
var ErrNotLinked = errors.New("radio: not linked")

// ErrNoAnswer: the request reached the radio, but no answer came back in
// time. It may have typed the send meanwhile: the sender must not deliver
// it another way too.
var ErrNoAnswer = errors.New("radio: no answer")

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
		return "", fmt.Errorf("%w: %v", ErrNoAnswer, err)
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
	// unknown: the requester could not be traced. It may be the AI's, so
	// it may not deliver.
	unknown bool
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
	dir = canonical(dir)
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
		if from.inside || from.unknown {
			return ReplyError + " the AI cannot send to itself"
		}
		return s.deliver(dir)
	}
	return ReplyError + " unknown request"
}

// canonical is dir with its symbolic links resolved: the AI and the
// viewer may spell the same board differently (/tmp and /private/tmp).
func canonical(dir string) string {
	if d, err := filepath.EvalSymlinks(dir); err == nil {
		return d
	}
	return filepath.Clean(dir)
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
		// What is unsent may cancel out (an answer and its undo): mark it
		// sent, or the board would count it unsent for good.
		if evs := st.Events(); len(evs) > 0 && evs[len(evs)-1].Op != "send" {
			st.Append(board.Event{Op: "send", T: board.SendTime()})
		}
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
		if errors.Is(err, errNotTaken) {
			return ReplyRefused
		}
		if errors.Is(err, errBusy) {
			s.pending = true
			return ReplyHeld
		}
		return ReplyError + " " + oneLine(err.Error())
	}
	if _, err := st.SendTyped(board.SendTime(), typed); err != nil {
		return ReplyTypedUnrecorded + " " + oneLine(err.Error())
	}
	return ReplyOK
}

// errNotTaken: the text was pasted but the AI did not show it in its
// input box (a dialog, a menu, or a mode that does not take text), so
// Enter was not pressed.
var errNotTaken = errors.New("the AI did not take the text")

// errBusy: the person started typing to the AI just before the paste.
var errBusy = errors.New("the person is typing")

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
