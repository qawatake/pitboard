package radio

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/qawatake/pitboard/internal/board"
)

type background struct {
	info     Session
	screen   *screen
	term     *term
	station  *station
	child    *os.Process
	attached atomic.Bool
	ended    chan struct{}
	flushed  chan struct{}
	lock     *os.File
}

func Spawn(dir, name string, argv []string) (Session, error) {
	var info Session
	exe, err := os.Executable()
	if err != nil {
		return info, err
	}
	args := append([]string{"_radio", name}, argv...)
	cmd := exec.Command(exe, args...)
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return info, err
	}
	defer pipe.Close()
	if err := cmd.Start(); err != nil {
		return info, err
	}
	// The worker closes its only pipe after exec succeeds and the socket
	// is serving. Neither the worker nor the agent inherits the caller's tty.
	var reply struct {
		Session
		Error string
	}
	if err := json.NewDecoder(pipe).Decode(&reply); err != nil {
		cmd.Wait()
		return info, fmt.Errorf("radio startup: %w", err)
	}
	if reply.Error != "" {
		cmd.Wait()
		return info, errors.New(reply.Error)
	}
	cmd.Process.Release()
	return reply.Session, nil
}

func Worker(args []string) error {
	if len(args) < 2 {
		return errors.New("missing radio command")
	}
	err := startWorker(args[0], args[1:])
	if err != nil {
		json.NewEncoder(os.Stdout).Encode(struct{ Error string }{err.Error()})
	}
	return err
}

func startWorker(name string, argv []string) error {
	dir, err := SocketDir()
	if err != nil {
		return err
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	id := make([]byte, 6)
	rand.Read(id)
	bg := &background{info: Session{ID: hex.EncodeToString(id), Name: name, PID: os.Getpid(), Agent: filepath.Base(argv[0]), Dir: cwd}}
	if name != "" {
		// Serialize named starts through publication of the new socket.
		lock, err := os.OpenFile(filepath.Join(dir, "spawn.lock"), os.O_CREATE|os.O_RDWR, 0600)
		if err != nil {
			return err
		}
		defer lock.Close()
		if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
			return err
		}
		bg.lock = lock
		sessions, err := Sessions()
		if err != nil {
			return err
		}
		for _, s := range sessions {
			if s.Unavailable {
				return errors.New("cannot check name while a radio is unavailable")
			}
			if s.Name == name {
				return fmt.Errorf("name %q already in use", name)
			}
		}
	}
	_, err = run(argv, bg)
	return err
}

// A spawned topic owns a new board for the lifetime of its PTY. Create it
// in the child's working directory, even when an ancestor has .pitboard:
// the child's sandbox may only allow writes here. Never adopt an old board.
func (b *background) prepareBoard(sock string) (cleanup func(), err error) {
	base, err := filepath.EvalSymlinks(b.info.Dir)
	if err != nil {
		return nil, err
	}
	root := filepath.Join(base, ".pitboard")
	err = os.Mkdir(root, 0700)
	created := err == nil
	if err != nil && !os.IsExist(err) {
		return nil, err
	}
	// Remove only the empty root we created. Leaving it behind would
	// hide any ancestor's boards after a failed exec.
	removeRoot := func() {
		if created {
			os.Remove(root)
		}
	}
	defer func() {
		if err != nil {
			removeRoot()
		}
	}()
	if fi, err := os.Lstat(root); err != nil || !fi.IsDir() {
		return nil, fmt.Errorf("spawn: expected a directory at %s (no symlinks)", root)
	}
	id := make([]byte, 8)
	rand.Read(id)
	st := board.Open(base, hex.EncodeToString(id))
	if err := os.Mkdir(st.Dir, 0700); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(st.Dir, linkFile), []byte(sock+"\n"), 0600); err != nil {
		os.Remove(st.Dir)
		return nil, err
	}
	b.info.Board, b.info.BoardID = st.Dir, st.Session
	return func() {
		os.Remove(filepath.Join(st.Dir, linkFile))
		os.Remove(st.Dir)
		removeRoot()
	}, nil
}

func (b *background) ready() {
	if b.lock != nil {
		b.lock.Close()
	}
	if err := json.NewEncoder(os.Stdout).Encode(b.info); err != nil {
		b.child.Kill()
	}
	os.Stdout.Close()
}

// Sessions uses live sockets as the registry. A crash may leave a socket
// behind but it cannot turn a reused OS pid into a target for kill.
func Sessions() ([]Session, error) {
	dir, err := SocketDir()
	if err != nil {
		return nil, err
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	list := []Session{}
	for _, entry := range files {
		if !strings.HasSuffix(entry.Name(), ".pty") || entry.Type()&os.ModeSocket == 0 {
			continue
		}
		reply, err := request(filepath.Join(dir, entry.Name()), "info")
		if errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.ENOENT) {
			continue
		}
		var s Session
		if err != nil || json.Unmarshal([]byte(reply), &s) != nil || s.ID+".pty" != entry.Name() {
			s = Session{ID: strings.TrimSuffix(entry.Name(), ".pty"), Unavailable: true}
		}
		list = append(list, s)
	}
	return list, nil
}

func Resolve(id string) (Session, error) {
	if raw, err := hex.DecodeString(id); err == nil && len(raw) == 6 {
		// A full spawn ID always takes precedence and reaches only its socket.
		full := Session{ID: id}
		path, err := full.socket()
		if err != nil {
			return Session{}, err
		}
		if _, err = os.Lstat(path); err == nil {
			return full, nil
		}
	}
	list, err := Sessions()
	if err != nil {
		return Session{}, err
	}
	var found Session
	for _, s := range list {
		if s.Unavailable {
			return Session{}, errors.New("radio unavailable, specify the full spawn ID")
		}
		if id == "" || !(strings.HasPrefix(s.ID, id) || s.Name == id || s.Board != "" && strings.HasPrefix(filepath.Base(s.Board), id)) {
			continue
		}
		if found.ID != "" {
			return Session{}, fmt.Errorf("ambiguous radio %q", id)
		}
		found = s
	}
	if found.ID == "" {
		return found, fmt.Errorf("no running radio %q", id)
	}
	return found, nil
}

func (s Session) socket() (string, error) {
	dir, err := SocketDir()
	return filepath.Join(dir, s.ID+".pty"), err
}

func (s Session) Kill() error {
	addr, err := s.socket()
	if err != nil {
		return err
	}
	reply, err := request(addr, "kill")
	if err != nil {
		return err
	}
	if reply != ReplyOK {
		return errors.New(reply)
	}
	return nil
}

func (b *background) control(c net.Conn, line string) bool {
	switch line {
	case "info":
		// Listing metadata is open to both sides. Polling it should not
		// start a chain of ps processes for every topic on every refresh.
		s := b.info
		s.Attached = b.attached.Load()
		json.NewEncoder(c).Encode(s)
		return true
	case "kill", "attach", "before-resize", "capture":
		from := b.station.who(c)
		if from.inside || from.unknown {
			fmt.Fprintln(c, "radio: denied from inside the agent or unknown process")
			return true
		}
	default:
		return false
	}
	if line == "capture" {
		json.NewEncoder(c).Encode(b.screen.text())
		return true
	}
	if line == "before-resize" {
		b.screen.mu.Lock()
		text := b.screen.beforeResize
		b.screen.mu.Unlock()
		json.NewEncoder(c).Encode(text)
		return true
	}
	if line == "kill" {
		if err := syscall.Kill(-b.child.Pid, syscall.SIGKILL); err != nil {
			fmt.Fprintln(c, err)
		} else {
			fmt.Fprintln(c, ReplyOK)
		}
		return true
	}
	if !b.attached.CompareAndSwap(false, true) {
		fmt.Fprintln(c, "radio: already attached")
		return true
	}
	defer b.attached.Store(false)
	fmt.Fprintln(c, ReplyOK)
	c.SetDeadline(time.Time{})
	b.watch(c)
	return true
}

type input struct {
	Cols, Rows int
	Keys       []byte
}

type winsize struct{ Rows, Cols, X, Y uint16 }

func setSize(master *os.File, cols, rows int) error {
	ws := winsize{Cols: uint16(cols), Rows: uint16(rows)}
	return ioctl(master.Fd(), tiocswinsz, uintptr(unsafe.Pointer(&ws)))
}

func (b *background) watch(c net.Conn) {
	dec := json.NewDecoder(c)
	// First frame must use the new terminal's size, even when the old
	// session has an unread change notification.
	resize := func(in input) bool {
		if in.Cols <= 0 || in.Rows <= 0 || in.Cols > 1024 || in.Rows > 512 {
			return false
		}
		b.screen.resize(in.Cols, in.Rows)
		return setSize(b.term.master, in.Cols, in.Rows) == nil
	}
	c.SetReadDeadline(time.Now().Add(Timeout))
	var first input
	if dec.Decode(&first) != nil || !resize(first) {
		return
	}
	c.SetReadDeadline(time.Time{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			var in input
			if dec.Decode(&in) != nil {
				return
			}
			if len(in.Keys) > 0 {
				b.term.keys(in.Keys)
			} else if !resize(in) {
				return
			}
		}
	}()
	// Keep PTY reads and board delivery independent of a slow terminal.
	tick := time.NewTicker(time.Second / 30)
	defer tick.Stop()
	for {
		last := false
		select {
		case <-done:
			return
		case <-b.ended:
			last = true
		case <-b.screen.changed:
			select {
			case <-done:
				return
			case <-b.ended:
				last = true
			case <-tick.C:
			}
		}
		c.SetWriteDeadline(time.Now().Add(Timeout))
		b.term.mu.Lock()
		paste := b.term.pasteMode
		b.term.mu.Unlock()
		mode := "\x1b[?2004l"
		if paste {
			mode = "\x1b[?2004h"
		}
		if _, err := io.WriteString(c, mode+b.screen.frame()); err != nil {
			c.Close()
			<-done
			return
		}
		if last {
			b.flushed <- struct{}{}
			return
		}
	}
}

func (s Session) Capture(previous bool) (string, error) {
	addr, err := s.socket()
	if err != nil {
		return "", err
	}
	op := "capture"
	if previous {
		op = "before-resize"
	}
	reply, err := request(addr, op)
	if err != nil {
		return "", err
	}
	var text string
	if err := json.Unmarshal([]byte(reply), &text); err != nil {
		return "", errors.New(reply)
	}
	if previous && text == "" {
		return "", errors.New("no screen saved before shrink")
	}
	return text, nil
}

// Attach runs in its own CLI process. The viewer suspends its key reader
// while this process owns the tty.
func (s Session) Attach(out io.Writer) error {
	saved, err := stty("-g")
	if err != nil {
		return errors.New("attach needs a terminal")
	}
	addr, err := s.socket()
	if err != nil {
		return err
	}
	c, err := dial(addr, Timeout)
	if err != nil {
		return err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(Timeout))
	fmt.Fprintln(c, "attach")
	reader := bufio.NewReader(c)
	reply, err := reader.ReadString('\n')
	if err != nil {
		return err
	}
	if strings.TrimSpace(reply) != ReplyOK {
		return errors.New(strings.TrimSpace(reply))
	}
	c.SetDeadline(time.Time{})
	return interact(c, reader, out, saved)
}

func interact(c net.Conn, reader io.Reader, out io.Writer, saved string) error {
	sigs := make(chan os.Signal, 4)
	signal.Notify(sigs, syscall.SIGWINCH, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(sigs)
	if _, err := stty("raw", "-echo"); err != nil {
		return err
	}
	defer stty(saved)
	fmt.Fprint(out, "\x1b[?1049h")
	defer fmt.Fprint(out, "\x1b[0m\x1b[?2004l\x1b[?25h\x1b[?1049l")
	enc := json.NewEncoder(c)
	var footer atomic.Pointer[string]
	resize := func() error {
		var ws winsize
		if err := ioctl(os.Stdin.Fd(), tiocgwinsz, uintptr(unsafe.Pointer(&ws))); err != nil {
			return err
		}
		if ws.Cols == 0 || ws.Rows == 0 {
			ws.Cols, ws.Rows = 120, 40
		}
		if ws.Cols > 1024 || ws.Rows > 512 {
			return errors.New("terminal exceeds 1024 columns or 512 rows")
		}
		hint := detachHint(int(ws.Cols), int(ws.Rows))
		footer.Store(&hint)
		if hint != "" {
			ws.Rows--
		}
		return enc.Encode(input{Cols: int(ws.Cols), Rows: int(ws.Rows)})
	}
	if err := resize(); err != nil {
		return err
	}
	events := make(chan []byte)
	go func() {
		defer close(events)
		for {
			buf := make([]byte, 4096)
			n, err := os.Stdin.Read(buf)
			if n > 0 {
				events <- buf[:n]
			}
			if err != nil {
				return
			}
		}
	}()
	done := make(chan error, 1)
	go func() {
		defer close(done)
		done <- drawAttached(out, reader, &footer)
	}()
	defer func() { c.Close(); <-done }()
	for {
		select {
		case err := <-done:
			return err
		case sig := <-sigs:
			if sig != syscall.SIGWINCH {
				return nil
			}
			if err := resize(); err != nil {
				return err
			}
		case keys, ok := <-events:
			if !ok {
				return nil
			}
			before, _, detach := bytes.Cut(keys, []byte{0x14}) // Ctrl+T
			if len(before) > 0 {
				if err := enc.Encode(input{Keys: before}); err != nil {
					return err
				}
			}
			if detach {
				return nil
			}
		}
	}
}

func detachHint(cols, rows int) string {
	if rows < 2 || cols < 6 {
		return ""
	}
	label := "Ctrl+T"
	if cols >= 16 {
		label += "  切り離す"
	}
	return fmt.Sprintf("\x1b[%d;1H\x1b[2m%s\x1b[0m\x1b[H", rows, label)
}
