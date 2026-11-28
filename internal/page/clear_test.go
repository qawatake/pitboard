package page

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/qawatake/pitboard/internal/board"
)

// SPEC.md "答え": clearing an answer records what u records when it takes
// an answer back, for every answer the line shows as its own; u brings it
// back.
func TestClearAnswer(t *testing.T) {
	b := open(t, src)
	ask := find(b.Page(false).Things, "unit")
	b.React(ask.Seen, "a")
	b.React(ask.Seen, "b")
	msg, err := b.Clear(ask.Seen)
	if err != nil || msg != "答え b を消しました: ページの単位 (u で戻す)" {
		t.Fatalf("clear: %q %v", msg, err)
	}
	// Both taken back: a does not show in b's place.
	if _, ok := b.State.React["unit"]; ok || b.Unsent != 0 {
		t.Errorf("after clearing: %+v unsent %d", b.State.React, b.Unsent)
	}
	if r := find(b.Page(false).Things, "unit").Right; r.Reaction != "" || r.Input != (Word{}) {
		t.Errorf("right end %+v", r)
	}
	if _, err := b.Clear(ask.Seen); !errors.Is(err, ErrNoAnswer) {
		t.Errorf("clear again: %v", err)
	}
	if msg, err := b.Undo(); err != nil || msg != "答え b を消したのを取り消しました: ページの単位" {
		t.Errorf("undo: %q %v", msg, err)
	}
	if e := b.State.React["unit"]; e.Value != "b" || b.Unsent != 1 {
		t.Errorf("after u: %+v unsent %d", e, b.Unsent)
	}
	b.Store.Append(board.Event{Op: "send"})
	if out, _ := b.Store.Changes(); len(out) != 1 || out[0] != "answer unit = b (プロジェクトごと)" {
		t.Errorf("changes %q", out)
	}
}

// An answer given before this screen opened (not in its history) is
// cleared too; once sent, the clearing is new input told as a retract,
// and bringing it back is the answer told again.
func TestClearSentAnswer(t *testing.T) {
	b := open(t, src)
	ask := find(b.Page(false).Things, "unit")
	b.React(ask.Seen, "a")
	b.Store.Append(board.Event{Op: "send"})
	if out, _ := b.Store.Changes(); len(out) != 1 || out[0] != "answer unit = a (セッションごと)" {
		t.Fatalf("changes %q", out)
	}
	b = Open(b.Store) // a later screen: nothing in its history
	if _, err := b.Clear(ask.Seen); err != nil {
		t.Fatal(err)
	}
	r := find(b.Page(false).Things, "unit").Right
	if r.Reaction != "" || r.Input != (Word{UndoingWord, ToneNeed}) || b.Unsent != 1 {
		t.Errorf("after clearing a sent answer: %+v unsent %d", r, b.Unsent)
	}
	// Brought back before it was sent: nothing to tell.
	b.Undo()
	r = find(b.Page(false).Things, "unit").Right
	if r.Reaction != "a" || r.Input.Text != "既読" || b.Unsent != 0 {
		t.Errorf("brought back unsent: %+v unsent %d", r, b.Unsent)
	}
	// Cleared and sent; then brought back: the answer again, unsent.
	b.Clear(ask.Seen)
	b.Store.Append(board.Event{Op: "send"})
	if out, _ := b.Store.Changes(); len(out) != 1 || out[0] != "retract answer unit = a (セッションごと)" {
		t.Fatalf("changes %q", out)
	}
	b.Load()
	b.Undo()
	r = find(b.Page(false).Things, "unit").Right
	if r.Reaction != "a" || r.Input != (Word{"未送信", ToneNeed}) || b.Unsent != 1 {
		t.Errorf("brought back after sending: %+v unsent %d", r, b.Unsent)
	}
	b.Store.Append(board.Event{Op: "send"})
	if out, _ := b.Store.Changes(); len(out) != 1 || out[0] != "answer unit = a (セッションごと)" {
		t.Errorf("changes %q", out)
	}
}

// The key guide: esc on an answered Ask, early to go.
func TestClearOffer(t *testing.T) {
	b := open(t, src)
	n := b.node("unit")
	has := func(o Offer) bool {
		for _, h := range o.Hints {
			if h.Do == "clear" && h.Key == "esc" && h.Word == "答えを消す" {
				return true
			}
		}
		return false
	}
	if has(b.Offer(n, Touch{Open: true})) {
		t.Error("offered on an Ask without an answer")
	}
	b.React(SeenOf(n), "a")
	n = b.node("unit")
	if o := b.Offer(n, Touch{Open: true}); !has(o) || o.Hints[0].Do != "answer" || o.Hints[1].Do != "clear" {
		t.Errorf("open: %+v", o.Hints)
	}
	if o := b.Offer(n, Touch{}); !has(o) || o.Hints[0].Do != "open" || o.Hints[1].Do != "clear" {
		t.Errorf("closed: %+v", o.Hints)
	}
	for _, tc := range []Touch{{Placed: true, Open: true}, {Auto: true}, {Locked: true}} {
		if has(b.Offer(n, tc)) {
			t.Errorf("offered with %+v", tc)
		}
	}
	if r := DropRank("clear"); r <= DropRank("link") || r >= DropRank("undo") {
		t.Errorf("clear drops at %d", r)
	}
}

// sendAndTell sends what is on the board and returns what the AI is told.
func sendAndTell(t *testing.T, b *Board) string {
	t.Helper()
	b.Store.Append(board.Event{Op: "send"})
	out, err := b.Store.Changes()
	if err != nil {
		t.Fatal(err)
	}
	b.Load()
	return strings.Join(out, "|")
}

// Only the answer the AI was told is retracted: a, then b, sent together,
// told b alone; clearing tells b's retract alone.
func TestClearRetractsWhatWasTold(t *testing.T) {
	b := open(t, src)
	ask := find(b.Page(false).Things, "unit")
	b.React(ask.Seen, "a")
	b.React(ask.Seen, "b")
	if got := sendAndTell(t, b); got != "answer unit = b (プロジェクトごと)" {
		t.Fatalf("changes %q", got)
	}
	b.Clear(ask.Seen)
	if got := sendAndTell(t, b); got != "retract answer unit = b (プロジェクトごと)" {
		t.Errorf("changes %q", got)
	}
}

// What goes back and forth between two sends to where the AI already is
// tells nothing, shows nothing pending and counts nothing.
func TestClearNetZeroTellsNothing(t *testing.T) {
	b := open(t, src)
	ask := find(b.Page(false).Things, "unit")
	b.React(ask.Seen, "a")
	sendAndTell(t, b)
	b.Clear(ask.Seen)
	if got := sendAndTell(t, b); got != "retract answer unit = a (セッションごと)" {
		t.Fatalf("changes %q", got)
	}
	b.Undo()
	b.Clear(ask.Seen)
	if r := find(b.Page(false).Things, "unit").Right; r.Reaction != "" || r.Input != (Word{}) || b.Unsent != 0 {
		t.Errorf("back where the AI is: %+v unsent %d", r, b.Unsent)
	}
	if got := sendAndTell(t, b); got != "" {
		t.Errorf("changes %q", got)
	}
	// The same the other way: answered, cleared, brought back.
	b.Undo() // the clear: a stands again, unsent
	b.Load()
	if got := sendAndTell(t, b); got != "answer unit = a (セッションごと)" {
		t.Fatalf("changes %q", got)
	}
	b.Clear(ask.Seen)
	b.Undo()
	if r := find(b.Page(false).Things, "unit").Right; r.Reaction != "a" || r.Input.Text != "既読" || b.Unsent != 0 {
		t.Errorf("cleared and brought back: %+v unsent %d", r, b.Unsent)
	}
}

// A clear and its u sent in a send the AI has not read: the AI hears
// neither, so the answer is still what it read (既読); a u after the
// clear was sent is new input (未送信).
func TestClearAndBackInOneSend(t *testing.T) {
	b := open(t, src)
	ask := find(b.Page(false).Things, "unit")
	b.React(ask.Seen, "a")
	sendAndTell(t, b)
	b.Clear(ask.Seen)
	b.Undo()
	b.Store.Append(board.Event{Op: "send"})
	b.Load()
	if r := find(b.Page(false).Things, "unit").Right; r.Reaction != "a" || r.Input.Text != "既読" || b.Unsent != 0 || b.Unread != 0 {
		t.Errorf("both sent, not read: %+v unsent %d unread %d", r, b.Unsent, b.Unread)
	}
	if out, _ := b.Store.Changes(); len(out) != 0 {
		t.Errorf("changes %q", out)
	}
	b.Load()
	b.Clear(ask.Seen)
	b.Store.Append(board.Event{Op: "send"})
	b.Load()
	b.Undo()
	if r := find(b.Page(false).Things, "unit").Right; r.Reaction != "a" || r.Input != (Word{"未送信", ToneNeed}) || b.Unsent != 1 {
		t.Errorf("clear sent, u not: %+v unsent %d", r, b.Unsent)
	}
}

// u does not bring an answer back onto an Ask the AI rewrote since: it
// says so and keeps the clear to take back (the line may be written back).
func TestClearUndoOnRewrittenAsk(t *testing.T) {
	b := open(t, src)
	ask := find(b.Page(false).Things, "unit")
	b.React(ask.Seen, "a")
	sendAndTell(t, b)
	b.Clear(ask.Seen)
	sendAndTell(t, b)
	write(t, b.Store, strings.Replace(src, "ページの単位", "板の単位", 1))
	b.Report.Load()
	if _, err := b.Undo(); err == nil || err.Error() != "報告が書き換わったので、答え a は戻せません: ページの単位" {
		t.Errorf("undo on a rewritten Ask: %v", err)
	}
	if len(b.Hist) != 2 || b.Unsent != 0 {
		t.Errorf("hist %d unsent %d", len(b.Hist), b.Unsent)
	}
	write(t, b.Store, src)
	b.Report.Load()
	if msg, err := b.Undo(); err != nil || msg != "答え a を消したのを取り消しました: ページの単位" {
		t.Errorf("undo on the Ask written back: %q %v", msg, err)
	}
}

// Undo of a clear writes its undos at once: when it cannot write, nothing
// is written and it can be tried again (no undo twice).
func TestClearUndoAllOrNothing(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes a read-only file")
	}
	b := open(t, src)
	ask := find(b.Page(false).Things, "unit")
	b.React(ask.Seen, "a")
	b.React(ask.Seen, "b")
	b.Clear(ask.Seen)
	n := len(b.Store.Events())
	os.Chmod(b.Store.EventsPath(), 0o444)
	if _, err := b.Undo(); err == nil {
		t.Fatal("undo wrote to a read-only record")
	}
	os.Chmod(b.Store.EventsPath(), 0o644)
	if len(b.Store.Events()) != n || len(b.Hist) != 3 {
		t.Fatalf("after a failed undo: %d events, hist %d", len(b.Store.Events())-n, len(b.Hist))
	}
	if _, err := b.Undo(); err != nil {
		t.Fatal(err)
	}
	evs := b.Store.Events()
	if len(evs) != n+2 || evs[n].Op != "undo" || evs[n+1].Op != "undo" || evs[n].Undo == evs[n+1].Undo {
		t.Errorf("undos %+v", evs[n:])
	}
	if e := b.State.React["unit"]; e.Value != "b" {
		t.Errorf("answer %+v", e)
	}
}

// An Ask the AI rewrote after an answer was told (an option's text, or
// its title), answered again: clearing takes back the answer from before
// the rewrite too, so the AI is told the latest one retracted, and the
// row says so (取り消し 未送信, one unsent).
func TestClearAfterRewrite(t *testing.T) {
	for name, rewrite := range map[string][2]string{
		"option text": {"プロジェクトごと", "リポジトリごと"},
		"title":       {"ページの単位", "板の単位"},
	} {
		t.Run(name, func(t *testing.T) {
			b := open(t, src)
			ask := find(b.Page(false).Things, "unit")
			b.React(ask.Seen, "a")
			if got := sendAndTell(t, b); got != "answer unit = a (セッションごと)" {
				t.Fatalf("changes %q", got)
			}
			now := strings.Replace(src, rewrite[0], rewrite[1], 1)
			write(t, b.Store, now)
			b.Report.Load()
			ask = find(b.Page(false).Things, "unit")
			b.React(ask.Seen, "b")
			told := sendAndTell(t, b)
			if !strings.HasPrefix(told, "answer unit = b (") {
				t.Fatalf("changes %q", told)
			}
			if _, err := b.Clear(ask.Seen); err != nil {
				t.Fatal(err)
			}
			r := find(b.Page(false).Things, "unit").Right
			if r.Reaction != "" || r.Input != (Word{UndoingWord, ToneNeed}) || b.Unsent != 1 {
				t.Errorf("after clearing: %+v unsent %d", r, b.Unsent)
			}
			if got := sendAndTell(t, b); got != "retract "+told {
				t.Errorf("changes %q, want the retract of %q", got, told)
			}
			// u restores exactly what it took: b on the line as it is.
			b.Undo()
			if r := find(b.Page(false).Things, "unit").Right; r.Reaction != "b" || b.Unsent != 1 {
				t.Errorf("after u: %+v unsent %d", r, b.Unsent)
			}
			if got := sendAndTell(t, b); got != told {
				t.Errorf("changes %q, want %q", got, told)
			}
		})
	}
}
