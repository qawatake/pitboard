package board

import (
	"sync"
	"testing"
)

func TestAppendNumbers(t *testing.T) {
	st := testStore(t)
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := st.Append(Event{Op: "thought", Text: "x"}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	evs := st.Events()
	if len(evs) != 20 {
		t.Fatalf("events = %d", len(evs))
	}
	for i, e := range evs {
		if e.N != i+1 {
			t.Fatalf("event %d has n=%d", i, e.N)
		}
	}
}

// UndoAnswer takes back every answer an Ask shows as its own (and no
// other); an undo of one of those undos brings that answer back.
func TestUndoAnswer(t *testing.T) {
	st := testStore(t)
	old, _ := st.Append(Event{Op: "react", ID: "unit", Value: "a", Option: "x", Line: "before"})
	a, _ := st.Append(Event{Op: "react", ID: "unit", Value: "a", Option: "x", Line: "now"})
	b, _ := st.Append(Event{Op: "react", ID: "unit", Value: "b", Option: "y", Line: "now"})
	other, _ := st.Append(Event{Op: "react", ID: "other", Value: "a", Option: "x", Line: "now"})
	answers, undos, err := st.UndoAnswer("unit", "now")
	if err != nil || len(answers) != 2 || answers[0].N != a.N || answers[1].N != b.N || len(undos) != 2 ||
		undos[0].Undo != a.N || undos[1].Undo != b.N || undos[1].N != other.N+2 {
		t.Fatalf("answers %+v undos %+v %v", answers, undos, err)
	}
	r := Replay(st.Events(), 0)
	if e := r.React["unit"]; e.Line != old.Line {
		t.Errorf("unit's answer now %+v, want only the one on another line", e)
	}
	if again, _, _ := st.UndoAnswer("unit", "now"); len(again) != 0 {
		t.Errorf("nothing to take back, took %+v", again)
	}
	st.Append(Event{Op: "undo", Undo: undos[1].N})
	if e := Replay(st.Events(), 0).React["unit"]; e.Value != "b" || e.Line != b.Line {
		t.Errorf("after the undo of the undo %+v, want b", e)
	}
	if got := changes(t, st); got != "answer other = a (x; question: gone)\nanswer unit = b (y)" {
		t.Errorf("changes %q", got)
	}
}
