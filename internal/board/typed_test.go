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
	if !typed.NeedsAI || !slices.Equal(typed.Lines, []string{"thought 1: a"}) || !slices.Equal(typed.Events, []int{1}) {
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
	if typed := st.Preview(); typed.NeedsAI {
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

// What is typed is one line: the lines, and the lines of a thought,
// joined by " / ", after "[board]".
func TestTypedLine(t *testing.T) {
	st := testStore(t)
	got := TypedLine(st, Typed{Lines: []string{`answer to "Push?": ok`, "thought 12 on impl (Build it): looks good\n  but\n\n  later", "hide (1): x"}})
	if got != `[board] answer to "Push?": ok / thought 12 on impl (Build it): looks good / but / later / hide (1): x` {
		t.Errorf("%q", got)
	}
	if strings.ContainsAny(got, "\n\r") {
		t.Error("more than one line")
	}
}

// The reminder to answer on the board and settle ends the typed line when
// the send brings thoughts, or thoughts delivered by an earlier send are
// still not settled at all.
func TestTypedLineRemindsOfUnsettled(t *testing.T) {
	st := testStore(t)
	// A first send brings thoughts: the reminder names them.
	st.Append(Event{Op: "thought", Text: "one"})
	st.Append(Event{Op: "thought", Text: "two"})
	typed := st.Preview()
	if got := TypedLine(st, typed); got != "[board] (AI: answer on the board as rows (pitboard new, set or ask), then settle thoughts 1 2 with pitboard -s s1 settle) / thought 1: one / thought 2: two" {
		t.Errorf("first: %q", got)
	}
	st.SendTyped(SendTime(), typed)
	// The AI settles 2 (--doing counts) but forgets 1: the next send reminds it of 1.
	if err := st.SettleAll([]Settlement{{2, "doing", "on it"}}); err != nil {
		t.Fatal(err)
	}
	st.Append(Event{Op: "react", ID: "q", Value: "a", Title: "Push?", Option: "ok"})
	typed = st.Preview()
	if got := TypedLine(st, typed); got != `[board] (AI: answer on the board as rows (pitboard new, set or ask), then settle thoughts 1 with pitboard -s s1 settle) / answer to "Push?": ok` {
		t.Errorf("forgotten: %q", got)
	}
	st.SendTyped(SendTime(), typed)
	// Settled: no reminder any more.
	st.Settle(1, "done")
	st.Append(Event{Op: "react", ID: "q", Value: "b", Title: "Push?", Option: "no"})
	if got := TypedLine(st, st.Preview()); got != `[board] answer to "Push?": no` {
		t.Errorf("settled: %q", got)
	}
}
