package viewer

import (
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/qawatake/pitboard/internal/board"
)

// frames counts the frames the viewer writes.
type frames struct {
	mu sync.Mutex
	n  int
}

func (f *frames) Write(p []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.n++
	return len(p), nil
}

func (f *frames) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.n
}

// What an input method commits comes in one read: on the comments screen
// it goes in at once and is drawn once, not a character at a time.
func TestCommittedTextIsDrawnOnce(t *testing.T) {
	st := testStore(t)
	st.Append(board.Event{Op: "thought", ID: "hook", Text: "コメント一"})
	a := testApp(t, st)
	a.handle(key{r: 'l'})
	a.handle(key{r: 'm'})
	if !a.onComments() || a.in == nil {
		t.Fatalf("not writing on the comments screen: view %d", a.view)
	}
	var f frames
	a.t.out = &f
	a.t.keys = make(chan key, 64)
	done := make(chan struct{})
	go func() { a.loop(); close(done) }()
	waitFor(t, func() bool { return f.count() == 1 }) // the first frame

	ks, _ := decodeKeys([]byte("日本語の入力"), new(bool))
	sendKeys(a.t.keys, ks, time.Now())
	waitFor(t, func() bool { return f.count() > 1 })
	close(a.t.keys)
	<-done
	if got := a.in.ed.String(); got != "日本語の入力" {
		t.Errorf("input %q", got)
	}
	if n := f.count() - 1; n != 1 {
		t.Errorf("%d frames for one read of %d characters, want 1", n, len(ks))
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for range 200 {
		if ok() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("timed out")
}

func TestSendKeysMarksAllButTheLast(t *testing.T) {
	c := make(chan key, 8)
	ks, _ := decodeKeys([]byte("あい\r"), new(bool))
	sendKeys(c, ks, time.Now())
	close(c)
	var got []string
	for k := range c {
		s := keyName(k)
		if k.more {
			s += "+"
		}
		got = append(got, s)
	}
	if s := strings.Join(got, " "); s != "あ+ い+ enter" {
		t.Errorf("got %q", s)
	}
}
