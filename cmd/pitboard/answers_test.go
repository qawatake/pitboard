package main

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/qawatake/pitboard/internal/board"
	"github.com/qawatake/pitboard/internal/radio"
)

// settledRows is the rows the latest settle of thought n carries.
func settledRows(st *board.Store, n int) []string {
	var rows []string
	for _, e := range st.Events() {
		if e.Op == "settle" && e.Thought == n {
			rows = e.Rows
		}
	}
	return rows
}

// A settle ties to its thought the rows the AI wrote (new, set, ask) since
// the thought was delivered, -q or not: not a Section, not one removed
// since, not one written before it came.
func TestSettleTiesTheRowsWritten(t *testing.T) {
	st := testStore(t)
	t.Chdir(st.Base)
	must := func(args ...string) {
		t.Helper()
		if out, err := runOut(t, args...); err != nil {
			t.Fatalf("%v: %v %s", args, err, out)
		}
	}
	must("new", "early", "書いておいた行", "--in", "あなたへ") // before the thought came
	th, _ := st.Append(board.Event{Op: "thought", Text: "どうする？", ID: "hook"})
	sendAll(st)
	must("new", "a-ans", "> どうする？", "--add", "入れる", "--in", "あなたへ")
	must("set", "hook", "state=doing", "-q")
	must("set", "あなたへ", "--add", "- 一行")
	must("new", "tmp", "消す行", "--in", "あなたへ")
	must("rm", "tmp")
	must("set", "unit", "ページの単位は？")
	must("settle", strconv.Itoa(th.N), "answered")
	if got := settledRows(st, th.N); !slices.Equal(got, []string{"a-ans", "hook", "unit"}) {
		t.Errorf("rows: %v", got)
	}
}

// Several thoughts settled in one call all get the rows written since the
// settle before; a --doing settle then --done keeps the rows of both.
func TestSettleRowsAcrossSettles(t *testing.T) {
	st := testStore(t)
	t.Chdir(st.Base)
	must := func(args ...string) {
		t.Helper()
		if out, err := runOut(t, args...); err != nil {
			t.Fatalf("%v: %v %s", args, err, out)
		}
	}
	st.Append(board.Event{Op: "thought", Text: "one"})   // 1
	st.Append(board.Event{Op: "thought", Text: "two"})   // 2
	st.Append(board.Event{Op: "thought", Text: "three"}) // 3
	sendAll(st)
	must("new", "x", "X", "--in", "あなたへ")
	must("settle", "--doing", "3", "looking")
	must("new", "y", "Y", "--in", "あなたへ")
	must("settle", "--done", "1", "a", "--done", "2", "b")
	must("new", "z", "Z", "--in", "あなたへ")
	must("settle", "3", "done")
	if got := settledRows(st, 1); !slices.Equal(got, []string{"y"}) {
		t.Errorf("1: %v", got)
	}
	if got := settledRows(st, 2); !slices.Equal(got, []string{"y"}) {
		t.Errorf("2: %v", got)
	}
	if got := settledRows(st, 3); !slices.Equal(got, []string{"x", "z"}) {
		t.Errorf("3: %v", got)
	}
}

// hookOut runs 'pitboard hook nudge' with stdin in.
func hookOut(t *testing.T, session, in string) string {
	t.Helper()
	var out strings.Builder
	if err := runHook([]string{"nudge"}, session, strings.NewReader(in), &out); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// linkTo makes st's board linked to a radio at sock (as 'pitboard link'
// leaves it) and the hook run inside that radio.
func linkTo(t *testing.T, st *board.Store) {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "r.sock")
	if err := os.WriteFile(filepath.Join(st.Dir, "radio"), []byte(sock+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if radio.Socket(st.Dir) != sock {
		t.Fatal("the link file is not where radio.Socket reads it")
	}
	t.Setenv(radio.Env, sock)
	prev := theAI
	theAI = func(string, int) bool { return true }
	t.Cleanup(func() { theAI = prev })
}

// The Stop hook holds the AI back once after a send with a thought and no
// row written since; the next stop, a send without a thought, or a row
// written lets it go. Outside a radio it does nothing.
func TestHookStop(t *testing.T) {
	st := testStore(t)
	t.Chdir(st.Base)
	t.Setenv("PITBOARD_SESSION", "")
	t.Setenv(radio.Env, "")
	deliver := func() {
		t.Helper()
		sendAll(st)
		if _, err := st.Changes(); err != nil {
			t.Fatal(err)
		}
	}
	st.Append(board.Event{Op: "thought", Text: "どうする？"})
	deliver()
	if got := hookOut(t, "s1", "{}"); got != "" {
		t.Fatalf("outside a radio: %q", got)
	}
	linkTo(t, st)
	if got := hookOut(t, "s1", `{"stop_hook_active": true}`); got != "" {
		t.Errorf("already continued by Stop: %q", got)
	}
	got := hookOut(t, "", "{}") // the board found by its link
	if !strings.Contains(got, `"decision":"block"`) || !strings.Contains(got, "board as a row") {
		t.Fatalf("first stop: %q", got)
	}
	if got := hookOut(t, "s1", "{}"); got != "" {
		t.Errorf("second stop: %q", got)
	}
	// A new thought answered with a -q write: let go, and a later turn
	// with no new send is not held back for it.
	st.Append(board.Event{Op: "thought", Text: "次は？"})
	deliver()
	if out, err := runOut(t, "set", "hook", "state=doing", "-q"); err != nil {
		t.Fatal(err, out)
	}
	if got := hookOut(t, "s1", "{}"); got != "" {
		t.Errorf("a -q write did not count: %q", got)
	}
	// A new thought settled with no row: held back once; the turns after
	// are not.
	st.Append(board.Event{Op: "thought", Text: "札だけ"})
	deliver()
	if got := hookOut(t, "s1", "{}"); got == "" {
		t.Error("not held back")
	}
	for i := range 2 {
		if got := hookOut(t, "s1", "{}"); got != "" {
			t.Errorf("turn %d after: %q", i, got)
		}
	}
	// A new thought answered with a row: let go.
	st.Append(board.Event{Op: "thought", Text: "まだ？"})
	deliver()
	if out, err := runOut(t, "new", "a-q", "> まだ？", "--in", "あなたへ"); err != nil {
		t.Fatal(err, out)
	}
	if got := hookOut(t, "s1", "{}"); got != "" {
		t.Errorf("answered: %q", got)
	}
	// A new thought answered by rewriting report.md (not a row command):
	// let go.
	st.Append(board.Event{Op: "thought", Text: "編集で"})
	deliver()
	later := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(st.ReportPath(), later, later); err != nil {
		t.Fatal(err)
	}
	if got := hookOut(t, "s1", "{}"); got != "" {
		t.Errorf("report.md rewritten: %q", got)
	}
	// A send of an answer only: nothing to write.
	st.Append(board.Event{Op: "react", ID: "unit", Value: "a", Option: "セッションごと"})
	deliver()
	if got := hookOut(t, "s1", "{}"); got != "" {
		t.Errorf("an answer only: %q", got)
	}
	// An agent the AI started (it inherits the radio's environment):
	// nothing.
	st.Append(board.Event{Op: "thought", Text: "子"})
	deliver()
	theAI = func(string, int) bool { return false }
	if got := hookOut(t, "s1", "{}"); got != "" {
		t.Errorf("a nested agent: %q", got)
	}
	theAI = func(string, int) bool { return true }
	// Linked to another radio: nothing.
	st.Append(board.Event{Op: "thought", Text: "別"})
	deliver()
	t.Setenv(radio.Env, filepath.Join(t.TempDir(), "other.sock"))
	if got := hookOut(t, "s1", "{}"); got != "" {
		t.Errorf("another radio: %q", got)
	}
}

// An edit taken back leaves the thought as it was: its earlier settle's
// rows stay.
func TestSettleRowsKeepThroughAnUndoneEdit(t *testing.T) {
	st := testStore(t)
	t.Chdir(st.Base)
	must := func(args ...string) {
		t.Helper()
		if out, err := runOut(t, args...); err != nil {
			t.Fatalf("%v: %v %s", args, err, out)
		}
	}
	th, _ := st.Append(board.Event{Op: "thought", Text: "one"})
	sendAll(st)
	must("new", "x", "X", "--in", "あなたへ")
	must("settle", "--doing", strconv.Itoa(th.N), "looking")
	ed, _ := st.Append(board.Event{Op: "edit", Thought: th.N, Text: "uno"})
	st.Append(board.Event{Op: "undo", Undo: ed.N})
	must("settle", strconv.Itoa(th.N), "done")
	if got := settledRows(st, th.N); !slices.Equal(got, []string{"x"}) {
		t.Errorf("rows: %v", got)
	}
}
