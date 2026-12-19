//go:build darwin

package radio

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"
	"unsafe"
)

const (
	tiocptygrant = 0x20007454
	tiocptyunlk  = 0x20007452
	tiocptygname = 0x40807453
	tiocswinsz   = 0x80087467
	tiocgwinsz   = 0x40087468
)

// Supported says whether this system can run a radio.
const Supported = true

// pasteGap is how long the line sits in the input box before Enter: an AI
// reading a paste and Enter in one read may take the Enter as part of the
// paste.
var pasteGap = 80 * time.Millisecond

// Run runs argv (the AI) in a pseudo-terminal and delivers what is sent on
// the boards linked to it, until the AI ends. It gives the AI's exit code.
func Run(argv []string, stderr io.Writer) (int, error) {
	return run(argv, nil)
}

func run(argv []string, bg *background) (int, error) {
	if len(argv) == 0 {
		return 2, errors.New("usage: pitboard radio -- COMMAND [ARGS...] (e.g. pitboard radio -- claude)")
	}
	dir, err := SocketDir()
	if err != nil {
		return 1, err
	}
	sock := filepath.Join(dir, fmt.Sprintf("%d.sock", os.Getpid()))
	if bg != nil {
		sock = filepath.Join(dir, bg.info.ID+".pty")
	} else {
		os.Remove(sock)
	}
	ln, err := net.Listen("unix", sock)
	if err != nil {
		return 1, err
	}
	defer os.Remove(sock)
	defer ln.Close()

	master, slave, err := openPty()
	if err != nil {
		return 1, fmt.Errorf("radio: cannot open a pseudo-terminal: %w", err)
	}
	slaveName := slave.Name()
	defer master.Close()
	if bg == nil {
		copySize(os.Stdin, master)
	} else if err := setSize(master, 120, 40); err != nil {
		slave.Close()
		return 1, err
	}

	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
	cmd.Env = append(os.Environ(), Env+"="+sock)
	var rollback func()
	if bg != nil {
		rollback, err = bg.prepareBoard(sock)
		if err != nil {
			slave.Close()
			return 1, err
		}
		cmd.Env = append(cmd.Env, "TERM=xterm-256color", "PITBOARD_SESSION="+bg.info.BoardID,
			"CODEX_THREAD_ID=", "CODEX_SESSION_ID=", "CLAUDE_CODE_SESSION_ID=")
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := cmd.Start(); err != nil {
		slave.Close()
		if rollback != nil {
			rollback()
		}
		return 127, err
	}
	slave.Close()

	r := &term{master: master}
	r.lead.escKeeps = agentOf(argv) == "codex"
	child := cmd.Process.Pid
	st := newStation(r.typeIn, func(c net.Conn) peer { return peerOf(peerPID(c), child, slaveName) })
	st.sock = sock
	if bg != nil {
		st.board = bg.info.Board
		st.fixed = true
		st.introduce = true
		r.waitForPaste = agentOf(argv) != ""
		bg.screen = newScreen(120, 40, master)
		bg.ended = make(chan struct{})
		bg.flushed = make(chan struct{}, 1)
		defer bg.screen.close()
		bg.term, bg.station, bg.child = r, st, cmd.Process
		st.control = bg.control
	}
	go st.serve(ln)
	// An AI whose sandbox stops it from connecting (Codex) links through
	// files left beside the socket.
	links := linkDir(sock)
	os.RemoveAll(links)
	if err := os.Mkdir(links, 0o700); err == nil {
		defer os.RemoveAll(links)
		stop := make(chan struct{})
		defer close(stop)
		go st.watchLinks(links, func(pid int, dir string) peer {
			if !linkCommand(pid, filepath.Base(dir)) {
				return peer{}
			}
			return peerOf(pid, child, slaveName)
		}, stop)
	}

	var out io.Writer = os.Stdout
	if bg != nil {
		out = bg.screen
	} else {
		if saved, err := stty("-g"); err == nil {
			if _, err := stty("raw", "-echo"); err == nil {
				defer stty(saved)
			}
		}
		go r.input(os.Stdin)
	}
	sigs := make(chan os.Signal, 4)
	signal.Notify(sigs, syscall.SIGWINCH, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(sigs)
	go func() {
		for s := range sigs {
			if s == syscall.SIGWINCH {
				if bg == nil {
					copySize(os.Stdin, master)
				}
				continue
			}
			cmd.Process.Signal(s)
		}
	}()

	if p := os.Getenv("PITBOARD_RADIO_TRACE"); p != "" && bg == nil {
		// For studying the AI's screen (dialogs): a copy of its output.
		if f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600); err == nil {
			defer f.Close()
			out = io.MultiWriter(os.Stdout, f)
		}
	}
	done := make(chan struct{})
	go func() { r.output(out); close(done) }()
	if bg != nil {
		bg.ready()
	}

	err = cmd.Wait()
	// The AI's last output may still be on its way through.
	select {
	case <-done:
	case <-time.After(200 * time.Millisecond):
	}
	if bg != nil {
		close(bg.ended)
		if bg.attached.Load() {
			select {
			case <-bg.flushed:
			case <-time.After(500 * time.Millisecond):
			}
		}
	}
	var ex *exec.ExitError
	if errors.As(err, &ex) {
		return ex.ExitCode(), nil
	}
	if err != nil {
		return 1, err
	}
	return 0, nil
}

// term is the AI's terminal as the radio holds it.
type term struct {
	master *os.File

	wmu sync.Mutex // one writer at a time: the person's keys or the board's line

	mu           sync.Mutex
	lead         lead // how the line in the input box starts, from the person's keys
	pasteMode    bool // the AI asked for bracketed paste
	waitForPaste bool // a newly spawned AI may still be starting up
	tail         []byte
	echo         *bytes.Buffer // the AI's output since typeIn pasted, while it looks for its echo
}

// input passes the person's keys to the AI.
func (t *term) input(r io.Reader) {
	buf := make([]byte, 4096)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			// Followed while holding the writer: keys that wait for a
			// paste to end go in after its Enter, and count after it.
			t.keys(buf[:n])
		}
		if err != nil {
			return
		}
	}
}

func (t *term) keys(data []byte) {
	t.wmu.Lock()
	defer t.wmu.Unlock()
	t.mu.Lock()
	t.lead.feed(data)
	t.mu.Unlock()
	t.master.Write(data)
}

// output passes the AI's screen to the person, noting whether it asked for
// bracketed paste.
func (t *term) output(w io.Writer) {
	buf := make([]byte, 32*1024)
	for {
		n, err := t.master.Read(buf)
		if n > 0 {
			t.mu.Lock()
			s := append(t.tail, buf[:n]...)
			if i, j := bytes.LastIndex(s, []byte("\x1b[?2004h")), bytes.LastIndex(s, []byte("\x1b[?2004l")); i >= 0 || j >= 0 {
				t.pasteMode = i > j
			}
			if len(s) > 8 {
				s = s[len(s)-8:]
			}
			t.tail = append(t.tail[:0], s...)
			if t.echo != nil && t.echo.Len() < 1<<20 {
				t.echo.Write(buf[:n])
			}
			t.mu.Unlock()
			w.Write(buf[:n])
		}
		if err != nil {
			return
		}
	}
}

// typeIn types msg into the AI's input box, pasted when the AI takes
// pastes, then presses Enter, but only once the AI has shown the text back
// (echoed it into its input box). A dialog or a menu does not show it, and
// Enter there would confirm what is selected (Yes): then Enter is not
// pressed, and errNotTaken says so. With the box starting with "!" or
// "/", nothing is typed: errCommand.
func (t *term) typeIn(msg string) error {
	t.mu.Lock()
	paste := t.pasteMode
	// Before the TUI starts, the terminal driver itself can echo a
	// message. Never mistake that echo for acceptance by the AI.
	if t.waitForPaste && !paste {
		t.mu.Unlock()
		return errNotTaken
	}
	t.echo = &bytes.Buffer{}
	t.mu.Unlock()
	defer func() {
		t.mu.Lock()
		t.echo = nil
		t.mu.Unlock()
	}()
	// Holding the writer: the person's keys cannot land inside the paste.
	t.wmu.Lock()
	defer t.wmu.Unlock()
	t.mu.Lock()
	command, typed := t.lead.command(), t.lead.n > 0
	t.mu.Unlock()
	if command {
		return errCommand
	}
	text := printable(msg)
	if typed {
		text = " " + text // apart from the draft the person left in the box
	}
	marks, n := echoMarks(text), len([]rune(text))
	if paste {
		text = "\x1b[200~" + text + "\x1b[201~"
	}
	if _, err := t.master.Write([]byte(text)); err != nil {
		return err
	}
	if !t.echoed(marks, n, echoWait) {
		return errNotTaken
	}
	time.Sleep(pasteGap)
	if _, err := t.master.Write([]byte("\r")); err != nil {
		return err
	}
	// Our Enter sent what was in the box, the person's draft too: it is
	// empty now.
	t.mu.Lock()
	t.lead.n = 0
	t.mu.Unlock()
	return nil
}

// echoWait is how long typeIn waits for the AI to show what was pasted.
var echoWait = 1500 * time.Millisecond

// echoed waits up to d for every mark to appear in the AI's output since
// the paste (escape sequences and spaces dropped: the AI draws its input
// box with cursor moves and wraps long lines), or the paste of n
// characters shown folded.
func (t *term) echoed(marks []string, n int, d time.Duration) bool {
	end := time.Now().Add(d)
	for {
		t.mu.Lock()
		seen := screenText(t.echo.Bytes())
		t.mu.Unlock()
		if folded(seen, n) {
			return true
		}
		all := true
		for _, m := range marks {
			if !strings.Contains(seen, m) {
				all = false
				break
			}
		}
		if all {
			return true
		}
		if time.Now().After(end) {
			return false
		}
		time.Sleep(30 * time.Millisecond)
	}
}

// folded says whether seen (screenText) shows a paste of about n
// characters folded, as the AIs show a long paste in their input box:
// Claude Code's "[Pasted text #1 +12 lines]", Codex's "[Pasted Content
// 1483 chars]". Codex's is taken only when its count is about n: a
// person's own long paste, folded in the box before, shows again when a
// dialog redraws the screen.
func folded(seen string, n int) bool {
	if strings.Contains(seen, "[Pastedtext#") {
		return true
	}
	for _, m := range codexFolded.FindAllStringSubmatch(seen, -1) {
		if c, err := strconv.Atoi(m[1]); err == nil && c >= n-32 && c <= n+32 {
			return true
		}
	}
	return false
}

var codexFolded = regexp.MustCompile(`\[PastedContent(\d+)chars\]`)

// echoMarks are the pieces of text whose showing up says the AI took it:
// its head ("[board]") and its last few characters, spaces dropped.
func echoMarks(text string) []string {
	r := []rune(strings.Join(strings.Fields(text), ""))
	head, tail := r, r
	if len(r) > 7 {
		head = r[:7]
	}
	if len(r) > 8 {
		tail = r[len(r)-8:]
	}
	return []string{string(head), string(tail)}
}

var escapes = regexp.MustCompile(`\x1b(\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(\x07|\x1b\\)|[PX^_][^\x1b]*\x1b\\|[()][0-9A-Za-z]|.)`)

// screenText is out with escape sequences, control characters and spaces
// dropped.
func screenText(out []byte) string {
	s := escapes.ReplaceAllString(string(out), "")
	return strings.Map(func(r rune) rune {
		if r <= ' ' || r == 0x7f || unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
}

// printable is s without control characters: typed raw, they would act as
// keys (ctrl+u empties the box, ESC starts a sequence).
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) {
			return -1
		}
		return r
	}, s)
}

func stty(args ...string) (string, error) {
	c := exec.Command("stty", args...)
	c.Stdin = os.Stdin
	out, err := c.Output()
	return strings.TrimSpace(string(out)), err
}

func ioctl(fd, req, arg uintptr) error {
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, req, arg); e != 0 {
		return e
	}
	return nil
}

// copySize gives to the size of from (a terminal).
func copySize(from, to *os.File) {
	var ws struct{ rows, cols, x, y uint16 }
	if ioctl(from.Fd(), tiocgwinsz, uintptr(unsafe.Pointer(&ws))) == nil {
		ioctl(to.Fd(), tiocswinsz, uintptr(unsafe.Pointer(&ws)))
	}
}

// openPty opens a pseudo-terminal pair with the standard library only.
func openPty() (master, slave *os.File, err error) {
	m, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		return nil, nil, err
	}
	fd := m.Fd()
	if err := ioctl(fd, tiocptygrant, 0); err != nil {
		m.Close()
		return nil, nil, err
	}
	if err := ioctl(fd, tiocptyunlk, 0); err != nil {
		m.Close()
		return nil, nil, err
	}
	buf := make([]byte, 128)
	if err := ioctl(fd, tiocptygname, uintptr(unsafe.Pointer(&buf[0]))); err != nil {
		m.Close()
		return nil, nil, err
	}
	name := string(buf[:bytes.IndexByte(buf, 0)])
	s, err := os.OpenFile(name, os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		m.Close()
		return nil, nil, err
	}
	return m, s, nil
}

// peerOf tells where the request from pid comes from. It walks the
// requester's parents up to child (the AI the radio started). A requester
// that has left that tree (double-forked, reparented to launchd) is still
// taken for the AI's when it shares the AI's session or terminal. One that
// cannot be traced (it has exited, ps fails) is unknown.
func peerOf(pid, child int, tty string) peer {
	if pid <= 0 {
		return peer{unknown: true}
	}
	start := pid
	var progs []proc // the programs from the requester up to child
	for i := 0; i < 64; i++ {
		ppid, prog := parentOf(pid)
		if pid == child {
			progs = append(progs, prog)
			return peer{inside: true, nested: agentsIn(progs) >= 2}
		}
		if pid <= 1 {
			break
		}
		if ppid == 0 {
			return peer{unknown: true}
		}
		progs = append(progs, prog)
		pid = ppid
	}
	if sameSession(start, child) || (tty != "" && ttyOf(start) == tty) {
		return peer{inside: true}
	}
	return peer{}
}

// proc is a process's program: its name, and whether it is a script a
// runtime (node, bun, deno) runs.
type proc struct {
	name   string
	script bool
}

// agentsIn counts the agents in a chain of programs, from the requester
// up to the AI. A script launcher of an agent running that agent's
// native program straight is one agent (npm's codex: node .../codex runs
// the native codex); an agent running another agent straight is two. The
// first agent above the requester is the AI (child itself, or one child
// runs: npx claude, a wrapper script); any other is an agent the AI
// started.
func agentsIn(progs []proc) int {
	n := 0
	for i, p := range progs {
		if !agentNames[p.name] {
			continue
		}
		if i > 0 && p.script && !progs[i-1].script && progs[i-1].name == p.name {
			continue // the launcher of the agent below
		}
		n++
	}
	return n
}

// linkCommand says whether pid runs 'pitboard ... link' for the board
// named session (the base of its directory): a link request left as a
// file names its pid, which the radio checks.
func linkCommand(pid int, session string) bool {
	out, err := exec.Command("ps", "-o", "command=", "-p", fmt.Sprint(pid)).Output()
	if err != nil {
		return false
	}
	return isLinkCommand(strings.Fields(string(out)), session)
}

// isLinkCommand says whether args (a command line) is 'pitboard ...
// link' and, when it names a session with -s, that session is the
// board's (an id or its first characters). Without -s the session came
// from $PITBOARD_SESSION, which ps does not show.
func isLinkCommand(args []string, session string) bool {
	if len(args) < 2 || progName(args[0]) != "pitboard" {
		return false
	}
	link := false
	for i, a := range args[1:] {
		var s string
		switch {
		case a == "link":
			link = true
			continue
		case a == "-s" && i+2 < len(args):
			s = args[i+2]
		case strings.HasPrefix(a, "-s="):
			s = strings.TrimPrefix(a, "-s=")
		default:
			continue
		}
		if !strings.HasPrefix(session, s) && !strings.HasPrefix(s, session) {
			return false
		}
	}
	return link
}

// sameSession says whether a and b are in the same session (setsid).
func sameSession(a, b int) bool {
	sa, err1 := syscall.Getsid(a)
	sb, err2 := syscall.Getsid(b)
	return err1 == nil && err2 == nil && sa == sb
}

// ttyOf is pid's controlling terminal as a path, or "".
func ttyOf(pid int) string {
	out, err := exec.Command("ps", "-o", "tty=", "-p", fmt.Sprint(pid)).Output()
	t := strings.TrimSpace(string(out))
	if err != nil || t == "" || strings.HasPrefix(t, "?") {
		return ""
	}
	return "/dev/" + strings.TrimPrefix(t, "/dev/")
}

// agentOf is the agent argv runs ("claude", "codex"), or "" when it is
// none of agentNames: argv[0], or what a launcher (npx, env) runs.
func agentOf(argv []string) string {
	for i, a := range argv {
		if i > 3 {
			break
		}
		if p := progName(a); agentNames[p] {
			return p
		}
	}
	return ""
}

// agentNames are the programs taken for an agent between a process and
// the AI: their boards are not the AI's.
var agentNames = map[string]bool{"claude": true, "codex": true}

// peerPID is the process at the other end of a Unix socket (LOCAL_PEERPID).
func peerPID(c net.Conn) int {
	uc, ok := c.(*net.UnixConn)
	if !ok {
		return 0
	}
	raw, err := uc.SyscallConn()
	if err != nil {
		return 0
	}
	pid := 0
	raw.Control(func(fd uintptr) {
		const solLocal, localPeerPID = 0, 2
		pid, _ = syscall.GetsockoptInt(int(fd), solLocal, localPeerPID)
	})
	return pid
}

// parentOf is pid's parent and the name of its program (for a script
// runtime, of the script: node .../claude is claude).
func parentOf(pid int) (int, proc) {
	out, err := exec.Command("ps", "-o", "ppid=,command=", "-p", fmt.Sprint(pid)).Output()
	if err != nil {
		return 0, proc{}
	}
	f := strings.Fields(string(out))
	if len(f) < 2 {
		return 0, proc{}
	}
	ppid := 0
	fmt.Sscan(f[0], &ppid)
	p := proc{name: progName(f[1])}
	if (p.name == "node" || p.name == "bun" || p.name == "deno") && len(f) > 2 {
		p = proc{name: progName(f[2]), script: true}
	}
	return ppid, p
}

func progName(w string) string {
	n := filepath.Base(strings.TrimPrefix(w, "-"))
	for _, ext := range []string{".js", ".mjs", ".cjs"} {
		n = strings.TrimSuffix(n, ext)
	}
	return n
}
