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

func TestClaudeWindowTitleStaysOutOfPrompt(t *testing.T) {
	for _, title := range []string{"\x1b]0;✳ pitboard 試用トピック（日本語）\a", "\x1b]2;検証中 ✳ test\x1b\\", "\x1b]1;✳ title\x9c"} {
		s := newScreen(80, 5, io.Discard)
		s.Write([]byte("❯ "))
		for i := range len(title) {
			s.Write([]byte{title[i]})
		}
		s.Write([]byte("hello"))
		if got := strings.TrimSpace(s.text()); got != "❯ hello" {
			t.Errorf("prompt = %q", got)
		}
		s.close()
	}
}

func TestAttachHintAcrossReads(t *testing.T) {
	var footer atomic.Pointer[string]
	hint := detachHint(40, 5)
	footer.Store(&hint)
	frame := "\x1b[?2004h" + frameStart + "入力中\r\n固定行\x1b[0m\x1b[1;7H"
	next := strings.Replace(frame, "入力中", "更新", 1) + showCursor
	var out strings.Builder
	err := drawAttached(&out, iotest.OneByteReader(strings.NewReader(frame+frame+next)), &footer)
	if err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, once := range []string{"\x1b[2J", "固定行", "入力中", "更新", "Ctrl+T"} {
		if strings.Count(got, once) != 1 {
			t.Fatalf("expected %q once in %q", once, got)
		}
	}
	if strings.Count(got, "\x1b[?2026h") != 2 || strings.Count(got, "\x1b[?2026l") != 2 || !strings.HasSuffix(got, showCursor) {
		t.Fatalf("incomplete frames %q", got)
	}
	if detachHint(5, 5) != "" || detachHint(40, 1) != "" || strings.Contains(detachHint(10, 5), "切り離す") {
		t.Fatal("hint must fit above the terminal's right and bottom edges")
	}
}
