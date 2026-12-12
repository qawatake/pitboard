package board

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// A typed send is delivered only if it delivers the events that were typed.
func TestSendTyped(t *testing.T) {
	st := testStore(t)
	st.Append(Event{Op: "thought", Text: "a"})
	typed := st.Preview()
	if !typed.NeedsAI || !typed.Thoughts || !slices.Equal(typed.Lines, []string{"thought 1: a"}) || !slices.Equal(typed.Events, []int{1}) {
		t.Fatalf("preview %+v", typed)
	}
	if ok, err := st.SendTyped(SendTime(), typed); !ok || err != nil {
		t.Fatalf("typed: %v %v", ok, err)
	}
	if got, _ := st.Changes(); len(got) != 0 || !st.TypedSince(0) {
		t.Errorf("changes after typed: %q", got)
	}
	// The person acted between typing and recording: not delivered; changes
	// gives all of it.
	st.Append(Event{Op: "thought", Text: "b"})
	typed = st.Preview()
	st.Append(Event{Op: "thought", Text: "c"})
	if ok, err := st.SendTyped(SendTime(), typed); ok || err != nil {
		t.Fatalf("typed with more: %v %v", ok, err)
	}
	if got, _ := st.Changes(); len(got) != 2 {
		t.Errorf("changes: %q", got)
	}
	// Only hides do not need the AI.
	st.Append(Event{Op: "hide", Key: "-|x", Title: "x"})
	if typed := st.Preview(); typed.NeedsAI || typed.Thoughts {
		t.Errorf("a hide: %+v", typed)
	}
}

// The AI rewrites report.md while the text is being typed (a title the
// lines quote changes): what was typed is still delivered, once.
func TestSendTypedReportRewritten(t *testing.T) {
	st := testStore(t)
	write := func(title string) {
		if err := os.WriteFile(st.ReportPath(), []byte("<Section title=\"s\">\n<Item id=\"impl\">"+title+"</Item>\n</Section>\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("実装する")
	st.Append(Event{Op: "thought", ID: "impl", Text: "c1", Title: "実装する"})
	typed := st.Preview()
	if !strings.Contains(strings.Join(typed.Lines, "\n"), "実装する") {
		t.Fatalf("preview %q", typed.Lines)
	}
	write("実装した") // while typing
	if ok, err := st.SendTyped(SendTime(), typed); !ok || err != nil {
		t.Fatalf("typed: %v %v", ok, err)
	}
	if got, _ := st.Changes(); len(got) != 0 {
		t.Errorf("delivered again: %q", got)
	}
}

// An answer alone carries no thought: nothing to settle.
func TestPreviewAnswerOnly(t *testing.T) {
	st := testStore(t)
	st.Append(Event{Op: "react", ID: "q", Value: "a"})
	if typed := st.Preview(); !typed.NeedsAI || typed.Thoughts {
		t.Errorf("answer: %+v", typed)
	}
}
