package viewer

import (
	"bytes"
	"context"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/qawatake/pitboard/internal/board"
)

// onHook puts the cursor on the Item "hook", pointed at by the person.
func onHook(t *testing.T, a *app) {
	t.Helper()
	a.render()
	a.handle(key{r: 'j'})
	a.render()
	wait(t, settleDelay)
	a.render()
	if a.top().cur != "hook" {
		t.Fatalf("cursor on %q", a.top().cur)
	}
}

// ---- sending ----

func TestSendNowhere(t *testing.T) {
	st := testStore(t)
	st.Append(board.Event{Op: "thought", Text: "a"})
	a := testApp(t, st)
	a.handle(key{r: 's'})
	if a.msg != "送りました。ただ AI が待っていないので、チャットで一言伝えてください。\n"+`次からは AI を pitboard radio -- COMMAND で起動するか、AI に pitboard wait を動かしてもらってください (pitboard help send)` {
		t.Errorf("msg %q", a.msg)
	}
	// The mark stays: the AI gets the thought from changes.
	if lines, _ := st.Changes(); strings.Join(lines, "\n") != "thought 1: a" {
		t.Errorf("changes after a failed wake: %q", lines)
	}
	// Wrapped, never cut: how to fix it can be read at any width.
	a.t.w = 50
	if b := plainLines(a.bottom()); strings.Contains(b, "…") || !strings.HasSuffix(b, "help send)") {
		t.Errorf("failure message lines: %q", b)
	}
}

// ctrl+s in the editor does nothing; enter writes, and s then sends.
func TestSendKeys(t *testing.T) {
	st := testStore(t)
	a := testApp(t, st)
	a.handle(key{r: 'm'})
	for _, r := range "思いつき" {
		a.handle(key{r: r})
	}
	a.handle(key{name: "ctrl+s"})
	if a.in == nil || len(st.Events()) != 0 {
		t.Fatalf("ctrl+s in the editor must do nothing: %+v", st.Events())
	}
	a.handle(key{name: "enter"})
	if a.in != nil || len(st.Events()) != 1 {
		t.Fatalf("enter must write without sending: %+v", st.Events())
	}
	a.handle(key{r: 's'})
	if len(st.Events()) != 2 || st.Events()[0].Text != "思いつき" || st.Events()[1].Op != "send" {
		t.Fatalf("s must send: %+v", st.Events())
	}
}

func TestSendRecordsOnlyWhenThereIsSomething(t *testing.T) {
	st := testStore(t)
	a := testApp(t, st)
	a.handle(key{r: 's'})
	if len(st.Events()) != 0 || a.msg != "未送信のものはありません" {
		t.Errorf("s with nothing: %d events, %q", len(st.Events()), a.msg)
	}
	st.Append(board.Event{Op: "thought", Text: "a"})
	a.handle(key{r: 's'})
	a.handle(key{r: 's'})
	n := 0
	for _, e := range st.Events() {
		if e.Op == "send" {
			n++
		}
	}
	if n != 1 || a.msg != "未送信のものはありません" {
		t.Errorf("sends %d, msg %q", n, a.msg)
	}
	// A thought taken back before it was sent: nothing to send.
	th, _ := st.Append(board.Event{Op: "thought", Text: "b"})
	st.Append(board.Event{Op: "retract", Thought: th.N})
	a.handle(key{r: 's'})
	if a.msg != "未送信のものはありません" {
		t.Errorf("only a taken-back thought: %q", a.msg)
	}
}

// safeBuf is a buffer read while another goroutine writes it.
type safeBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *safeBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *safeBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// The wait polls at its usual pace here (board's tests shorten it).
func TestWaitWaitsForASend(t *testing.T) {
	st := testStore(t)
	st.Append(board.Event{Op: "thought", Text: "before"})
	var out safeBuf
	done := make(chan error)
	go func() { done <- st.Wait(context.Background(), 0, &out) }()
	deadline := time.Now().Add(2 * time.Second)
	for st.Waiter() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if st.Waiter() != os.Getpid() {
		t.Fatalf("waiter %d", st.Waiter())
	}
	// Not sent yet: it keeps waiting.
	st.Append(board.Event{Op: "thought", Text: "two"})
	time.Sleep(50 * time.Millisecond)
	select {
	case <-done:
		t.Fatal("wait ended before a send")
	default:
	}
	// The viewer sees it and sends; the wait delivers it.
	a := testApp(t, st)
	a.render()
	if !strings.Contains(reEsc.ReplaceAllString(a.overlayRight("", a.sendMark()), ""), "AI 待機中") {
		t.Errorf("top right: %q", reEsc.ReplaceAllString(a.overlayRight("", a.sendMark()), ""))
	}
	a.handle(key{r: 's'})
	if a.msg != "送りました" {
		t.Errorf("msg %q", a.msg)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("wait did not end after the send")
	}
	if out.String() != "thought 1: before\nthought 2: two\n" {
		t.Errorf("out %q", out.String())
	}
	a.loadEvents()
	if a.b.Waiter || st.Waiter() != 0 {
		t.Error("still shown as waiting")
	}
}
