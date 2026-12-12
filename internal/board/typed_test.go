package board

import (
	"slices"
	"testing"
)

// A typed send is delivered only if what it delivers is what was typed.
func TestSendTyped(t *testing.T) {
	st := testStore(t)
	st.Append(Event{Op: "thought", Text: "a"})
	lines, needs := st.Preview()
	if !needs || !slices.Equal(lines, []string{"thought 1: a"}) {
		t.Fatalf("preview %q %v", lines, needs)
	}
	if ok, err := st.SendTyped(SendTime(), lines); !ok || err != nil {
		t.Fatalf("typed: %v %v", ok, err)
	}
	if got, _ := st.Changes(); len(got) != 0 || !st.TypedSince(0) {
		t.Errorf("changes after typed: %q", got)
	}
	// The person acted between typing and recording: not delivered; changes
	// gives all of it.
	st.Append(Event{Op: "thought", Text: "b"})
	lines, _ = st.Preview()
	st.Append(Event{Op: "thought", Text: "c"})
	if ok, err := st.SendTyped(SendTime(), lines); ok || err != nil {
		t.Fatalf("typed with more: %v %v", ok, err)
	}
	if got, _ := st.Changes(); len(got) != 2 {
		t.Errorf("changes: %q", got)
	}
	// Only hides do not need the AI.
	st.Append(Event{Op: "hide", Key: "-|x", Title: "x"})
	if _, needs := st.Preview(); needs {
		t.Error("a hide needs the AI")
	}
}
