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
//
// An AI whose sandbox stops it from connecting to the socket (Codex) links
// through files instead: it leaves its request in a directory beside the
// socket (linkDir) and waits for the radio's reply there. Only a link
// goes this way; a deliver comes from outside the AI, over the socket.
package radio

import (
	"bufio"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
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
	ReplyHeld    = "held"    // from an older radio: the person was typing to the AI; delivered once the input box was free
	ReplyNothing = "nothing" // nothing to send
	ReplyRefused = "refused" // the AI did not take the text (a dialog, a menu): not sent
	ReplyCommand = "command" // the input box starts with ! (shell) or / (a command): not sent
	ReplyError   = "error"   // the rest of the line says why
	// ReplyTypedUnrecorded: typed into the AI's chat, but the send could
	// not be recorded. It must not be delivered another way.
	ReplyTypedUnrecorded = "typed-unrecorded"
)

// Timeout bounds one request on the socket.
var Timeout = 5 * time.Second

// Session identifies a live detached radio and its canonical board directory.
type Session struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	PID         int    `json:"pid"`
	Agent       string `json:"agent"`
	Dir         string `json:"dir"`
	Board       string `json:"board"`
	BoardID     string `json:"board_id"`
	Attached    bool   `json:"attached"`
	Unavailable bool   `json:"unavailable"`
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
	// Checked before asking: a link that fails changes nothing.
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return fmt.Errorf("radio: no board at %s", dir)
	}
	old := Socket(dir)
	if old != "" && old != sock {
		// The board may be another AI's, linked through its own radio. In
		// a sandbox that stops the connection, the radio checks it.
		if live, known := probe(old); known && live {
			return errors.New(errOtherRadio)
		}
	}
	reply, err := request(sock, "link "+dir)
	if blocked(err) {
		reply, err = requestFile(sock, "link "+dir)
	}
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

// errOtherRadio: the board is linked to a radio that is still running.
const errOtherRadio = "radio: the board is linked to another radio"

// probe says whether a radio listens on sock; known is false when a
// sandbox stops the connection and it cannot tell.
func probe(sock string) (live, known bool) {
	c, err := dial(sock, time.Second)
	if blocked(err) {
		return false, false
	}
	if err != nil {
		return false, true
	}
	c.Close()
	return true, true
}

// dial connects to a radio's socket.
var dial = func(sock string, d time.Duration) (net.Conn, error) { return net.DialTimeout("unix", sock, d) }

// blocked says whether err is a sandbox stopping the connection to the
// socket, not the radio being gone.
func blocked(err error) bool {
	return errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES)
}

// ErrNotLinked: the board is linked to no radio.
var ErrNotLinked = errors.New("radio: not linked")

// ErrNoAnswer: the request reached the radio, but no answer came back in
// time. It may have typed the send meanwhile: the sender must not deliver
// it another way too.
var ErrNoAnswer = errors.New("radio: no answer")

func request(sock, line string) (string, error) {
	c, err := dial(sock, Timeout)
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

// linkDir is where an AI that cannot reach the socket leaves its link
// request: beside the socket, in the radio's directory only this user can
// enter.
func linkDir(sock string) string { return sock + ".link" }

// Suffixes of the files in linkDir: a request, the radio's reply to it.
const (
	reqSuffix   = ".req"
	replySuffix = ".reply"
)

// requestFile asks the radio through linkDir: it writes line and its own
// pid as a request, then waits for the reply beside it. The radio checks
// that the pid is a 'pitboard link' the AI runs before it answers.
func requestFile(sock, line string) (string, error) {
	d := linkDir(sock)
	if fi, err := os.Stat(d); err != nil || !fi.IsDir() {
		return "", fmt.Errorf("radio: cannot connect to %s (a sandbox?), and this radio takes no link file: start it again with a newer pitboard", sock)
	}
	name := filepath.Join(d, fmt.Sprintf("%d-%d", os.Getpid(), time.Now().UnixNano()))
	req, reply := name+reqSuffix, name+replySuffix
	if err := writeAtomic(req, fmt.Sprintf("%s\n%d\n", line, os.Getpid())); err != nil {
		return "", fmt.Errorf("radio: cannot leave a link request: %w", err)
	}
	defer os.Remove(req)
	defer os.Remove(reply)
	end := time.Now().Add(Timeout)
	for {
		if b, err := os.ReadFile(reply); err == nil {
			return strings.TrimSpace(string(b)), nil
		}
		if time.Now().After(end) {
			return "", fmt.Errorf("%w: the radio did not take the link request in %s", ErrNoAnswer, Timeout)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// writeAtomic writes s to path so that a reader sees all of it or none.
func writeAtomic(path, s string) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(s), 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// station is the radio's side: the board linked to it and how to type
// into the AI's terminal.
type station struct {
	control func(net.Conn, string) bool // detached sessions only
	// typeIn types one line into the AI's input box and presses Enter.
	typeIn func(msg string) error
	// who says where a request comes from (see peer).
	who func(c net.Conn) peer

	// sock is the radio's own socket ("" in tests that need none).
	sock string

	mu        sync.Mutex
	board     string
	fixed     bool // spawned radios keep their own board, even across /clear
	introduce bool // include setup instructions in the first successful delivery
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

func newStation(typeIn func(string) error, who func(net.Conn) peer) *station {
	return &station{typeIn: typeIn, who: who}
}

// watchLinks answers the link requests left in d (see requestFile) until
// stop is closed. whoPID says where the request's pid, asking to link the
// board in dir, comes from; only a link is taken this way. Link could not
// check from the sandbox whether the board is linked to another radio
// still running: the radio checks it here.
func (s *station) watchLinks(d string, whoPID func(pid int, dir string) peer, stop <-chan struct{}) {
	t := time.NewTicker(50 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
		}
		ents, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		for _, e := range ents {
			if !strings.HasSuffix(e.Name(), reqSuffix) {
				continue
			}
			req := filepath.Join(d, e.Name())
			b, err := os.ReadFile(req)
			os.Remove(req)
			if err != nil {
				continue
			}
			reply := ReplyError + " not a link request"
			line, rest, _ := strings.Cut(string(b), "\n")
			pid, err := strconv.Atoi(strings.TrimSpace(rest))
			if dir, ok := strings.CutPrefix(line, "link "); ok && err == nil && pid > 0 {
				if old := Socket(dir); old != "" && old != s.sock {
					// The radio runs outside the sandbox: it can connect.
					if c, err := net.DialTimeout("unix", old, time.Second); err == nil {
						c.Close()
						reply = ReplyError + " " + errOtherRadio
						writeAtomic(strings.TrimSuffix(req, reqSuffix)+replySuffix, reply+"\n")
						continue
					}
				}
				reply = s.handle(line, whoPID(pid, dir))
			}
			writeAtomic(strings.TrimSuffix(req, reqSuffix)+replySuffix, reply+"\n")
		}
	}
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
			line = strings.TrimSpace(line)
			if s.control != nil && s.control(c, line) {
				return
			}
			fmt.Fprintln(c, s.handle(line, s.who(c)))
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
		defer s.mu.Unlock()
		if s.fixed && s.board != dir {
			return ReplyError + " spawned radio already has a board; use pitboard path without -s"
		}
		s.board = dir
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
// records it as sent and delivered. It types at once, whatever is in the
// input box: a draft the person left there goes with it, joined to it.
func (s *station) deliver(dir string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.board != dir {
		return ReplyError + " " + MovedOn
	}
	st := storeOf(dir)
	typed := st.Preview()
	if len(typed.Events) == 0 {
		// What is unsent may cancel out (an answer and its undo): mark it
		// sent, or the board would count it unsent for good.
		if evs := st.Events(); len(evs) > 0 && evs[len(evs)-1].Op != "send" {
			st.Append(board.Event{Op: "send", T: board.SendTime()})
		}
		return ReplyNothing
	}
	if !typed.NeedsAI || len(typed.Lines) == 0 {
		// Only hide / unhide: nothing to wake the AI for.
		if _, err := st.Append(board.Event{Op: "send", T: board.SendTime()}); err != nil {
			return ReplyError + " " + oneLine(err.Error())
		}
		return ReplyOK
	}
	line := board.TypedLine(st, typed)
	if s.introduce {
		const intro = " (Read pitboard -h. Use pitboard path without -s to report and settle comments. Already linked.)"
		line = board.TypedHead + intro + strings.TrimPrefix(line, board.TypedHead)
	}
	if err := s.typeIn(line); err != nil {
		if errors.Is(err, errNotTaken) {
			return ReplyRefused
		}
		if errors.Is(err, errCommand) {
			return ReplyCommand
		}
		return ReplyError + " " + oneLine(err.Error())
	}
	s.introduce = false
	if _, err := st.SendTyped(board.SendTime(), typed); err != nil {
		return ReplyTypedUnrecorded + " " + oneLine(err.Error())
	}
	return ReplyOK
}

// errNotTaken: the text was pasted but the AI did not show it in its
// input box (a dialog, a menu, or a mode that does not take text), so
// Enter was not pressed.
var errNotTaken = errors.New("the AI did not take the text")

// errCommand: the person's line in the input box starts with "!"
// (Claude Code runs it as a shell command) or "/" (a command): the
// board's line would join it, so nothing was typed.
var errCommand = errors.New("the input box starts with ! or /")

// MovedOn: the radio's AI has linked another board since (a /clear, a new
// session in the same terminal).
const MovedOn = "the AI in this radio has moved on to another board"

func oneLine(s string) string { return strings.ReplaceAll(s, "\n", " ") }
