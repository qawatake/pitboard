package radio

import (
	"io"
	"strings"
	"sync/atomic"
	"testing"
	"testing/iotest"
	"time"
)

func TestDetachedScreen(t *testing.T) {
	r, w := io.Pipe()
	defer r.Close()
	s := newScreen(24, 6, w)
	defer s.close()
	go func() { s.Write([]byte("\x1b[2;3H\x1b[6n")) }()
	reply := make(chan string, 1)
	go func() {
		buf := make([]byte, 6)
		io.ReadFull(r, buf)
		reply <- string(buf)
	}()
	select {
	case got := <-reply:
		if got != "\x1b[2;3R" {
			t.Fatalf("cursor response %q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no cursor response while detached")
	}
	s.Write([]byte("old\x1b[2J\x1b[H\x1b]0;old title\a承認しますか？\r\n\x1b[32mYes\x1b[m  No\x1b[?25l"))
	s.resize(24, 6)
	for _, width := range []int{24, 32, 20} {
		s.resize(width, 6)
		f := s.frame()
		if strings.Contains(f, "old") || strings.Contains(f, "\a") || !strings.Contains(f, "承認しますか？") || !strings.Contains(f, "Yes") || strings.Contains(f, "\x1b[?25h") {
			t.Fatalf("bad frame %q", f)
		}
		dst := newScreen(width, 6, io.Discard)
		dst.Write([]byte(f))
		if dst.text() != s.text() {
			t.Errorf("restored %q want %q", dst.text(), s.text())
		}
		dst.close()
	}
	s.Write([]byte("\x1b[?25h\x1b7\x1b[?25l\x1b8"))
	if !strings.Contains(s.frame(), "\x1b[?25h") {
		t.Fatal("restored cursor should be visible")
	}
}

func TestAttachHintAcrossReads(t *testing.T) {
	var footer atomic.Pointer[string]
	hint := detachHint(40, 5)
	footer.Store(&hint)
	frame := "\x1b[H\x1b[2J入力中\x1b[1;7H"
	var out strings.Builder
	err := drawAttached(&out, iotest.OneByteReader(strings.NewReader(frame+frame)), &footer)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.ReplaceAll(frame, "\x1b[2J", "\x1b[2J"+hint)
	if out.String() != want+want || !strings.Contains(hint, "Ctrl+T") {
		t.Fatalf("bad frames %q", out.String())
	}
	if detachHint(5, 5) != "" || detachHint(40, 1) != "" || strings.Contains(detachHint(10, 5), "切り離す") {
		t.Fatal("hint must fit above the terminal's right and bottom edges")
	}
}
