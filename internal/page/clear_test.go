package page

import (
	"errors"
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
