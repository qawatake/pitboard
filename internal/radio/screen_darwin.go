package radio

import (
	"bytes"
	"fmt"
	"io"
	"strings"
	"sync"
	"unicode/utf8"

	"charm.land/cvt"
)

// A screen belongs to the radio, including while nobody is watching. Keep
// answering terminal queries. Replaying the PTY stream on reconnect would
// repeat side effects and resizing alone cannot restore a paused dialog.
type screen struct {
	mu           sync.Mutex
	vt           *cvt.Emulator
	changed      chan struct{}
	beforeResize string
	titlePrefix  string
	inTitle      bool
}

func newScreen(cols, rows int, replies io.Writer) *screen {
	s := &screen{vt: cvt.NewEmulator(cols, rows), changed: make(chan struct{}, 1)}
	go func() {
		if _, err := io.Copy(replies, s.vt); err != nil {
			// Drain any later replies so the emulator can finish processing
			// the last bytes even if the PTY has already closed.
			io.Copy(io.Discard, s.vt)
		}
	}()
	return s
}

func (s *screen) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.vt.Close()
}

func (s *screen) notify() {
	select {
	case s.changed <- struct{}{}:
	default:
	}
}

func (s *screen) Write(data []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.vt.Write(s.withoutTitles(data))
	s.notify()
	return len(data), err
}

// OSC 0/1/2 set the host title/icon, which the detached screen never uses.
// cvt v1.0.0 treats a UTF-8 continuation byte 0x9c (e.g. in Claude's ✳)
// as a string terminator. The remainder then appears at the input cursor.
// Consume only these commands, including across PTY reads. Other OSCs,
// such as color queries, still go to the emulator.
func (s *screen) withoutTitles(data []byte) []byte {
	if s.titlePrefix != "" {
		data = append([]byte(s.titlePrefix), data...)
		s.titlePrefix = ""
	}
	var out []byte
	for len(data) > 0 {
		if s.inTitle {
			// A standalone 8-bit ST ends the title. Inside a multibyte
			// rune the same byte is ordinary text.
			if !utf8.FullRune(data) {
				s.titlePrefix = string(data)
				return out
			}
			switch data[0] {
			case '\x1b':
				s.inTitle = false
				continue // ST (ESC \) or the start of another sequence
			case '\a', '\x18', '\x1a', '\x9c':
				s.inTitle = false
			}
			_, n := utf8.DecodeRune(data)
			data = data[n:]
			continue
		}
		i := bytes.Index(data, []byte("\x1b]"))
		if i < 0 {
			if data[len(data)-1] == '\x1b' {
				s.titlePrefix = "\x1b"
				data = data[:len(data)-1]
			}
			if out == nil {
				return data
			}
			return append(out, data...)
		}
		out = append(out, data[:i]...)
		data = data[i:]
		if len(data) < 4 {
			s.titlePrefix = string(data)
			break
		}
		if data[2] >= '0' && data[2] <= '2' && data[3] == ';' {
			s.inTitle = true
			data = data[4:]
			continue
		}
		out = append(out, data[:2]...)
		data = data[2:]
	}
	return out
}

func (s *screen) resize(cols, rows int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cols != s.vt.Width() || rows != s.vt.Height() {
		if cols < s.vt.Width() || rows < s.vt.Height() {
			s.beforeResize = s.vt.String()
		}
		s.vt.Resize(cols, rows)
	}
	s.notify()
}

func (s *screen) text() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.vt.String()
}

// frame is self-contained, so a slow viewer can skip any number of updates.
func (s *screen) frame() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.vt.CursorPosition()
	var b strings.Builder
	b.WriteString(frameStart)
	b.WriteString(strings.ReplaceAll(s.vt.Render(), "\n", "\r\n"))
	fmt.Fprintf(&b, "\x1b[0m\x1b[%d;%dH", p.Y+1, p.X+1)
	if !s.vt.CursorHidden() {
		b.WriteString("\x1b[?25h")
	}
	return b.String()
}
