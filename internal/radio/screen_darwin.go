package radio

import (
	"fmt"
	"io"
	"strings"
	"sync"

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
	n, err := s.vt.Write(data)
	s.notify()
	return n, err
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
	b.WriteString("\x1b[?25l\x1b[0m\x1b[H\x1b[2J")
	b.WriteString(strings.ReplaceAll(s.vt.Render(), "\n", "\r\n"))
	fmt.Fprintf(&b, "\x1b[0m\x1b[%d;%dH", p.Y+1, p.X+1)
	if !s.vt.CursorHidden() {
		b.WriteString("\x1b[?25h")
	}
	return b.String()
}
