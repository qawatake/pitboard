package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/qawatake/pitboard/internal/board"
)

// nudgeBoard is a board linked to a radio, the hook run inside it.
func nudgeBoard(t *testing.T) *board.Store {
	t.Helper()
	st := testStore(t)
	t.Chdir(st.Base)
	t.Setenv("PITBOARD_SESSION", "")
	linkTo(t, st)
	return st
}

// typeSend sends what is unsent as the radio does, and returns the line it
// typed.
func typeSend(t *testing.T, st *board.Store) string {
	t.Helper()
	typed := st.Preview()
	line := board.TypedLine(st, typed)
	if ok, err := st.SendTyped(board.SendTime(), typed); !ok || err != nil {
		t.Fatalf("typed: %v %v", ok, err)
	}
	return line
}

// comment writes a thought and types its send.
func comment(t *testing.T, st *board.Store, text string) string {
	t.Helper()
	st.Append(board.Event{Op: "thought", Text: text})
	return typeSend(t, st)
}

// entry is a transcript's line: the JSON of format, its %s filled with
// texts (as JSON strings), and the time now.
func entry(format string, texts ...string) string {
	var args []any
	for _, s := range texts {
		b, _ := json.Marshal(s)
		args = append(args, string(b))
	}
	return `{"timestamp":"` + time.Now().UTC().Format("2006-01-02T15:04:05.000Z") + `",` + fmt.Sprintf(format, args...) + "}\n"
}

func queued(s string) string {
	return entry(`"type":"queue-operation","operation":"enqueue","content":%s`, s)
}

func userSaid(s string) string {
	return entry(`"type":"user","message":{"role":"user","content":%s}`, s)
}

// transcript writes lines as a transcript and returns the hook's input
// that names it.
func transcript(t *testing.T, lines ...string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "t.jsonl")
	if err := os.WriteFile(p, []byte(strings.Join(lines, "")), 0o600); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(map[string]string{"transcript_path": p})
	return string(b)
}

func wantHold(t *testing.T, what, in string, want bool) {
	t.Helper()
	if got := hookOut(t, "s1", in); (got != "") != want {
		t.Errorf("%s: held back %v, want %v (%q)", what, got != "", want, got)
	}
}

// stops is the stop and pass records of ai.jsonl.
func stops(st *board.Store) string {
	var out []string
	for _, r := range st.AIRecords() {
		if r.Op == "stop" || r.Op == "pass" {
			out = append(out, fmt.Sprintf("%s %d", r.Op, r.Send))
		}
	}
	return strings.Join(out, ", ")
}

// A typed send still in the AI's queue does not hold it back, and nothing
// is recorded; once handed over, it does, once.
func TestNudgeWaitsUntilHandedOver(t *testing.T) {
	for name, given := range map[string]func(string) string{
		"starts a turn": userSaid,
		"blocks": func(s string) string {
			return entry(`"type":"user","message":{"content":[{"type":"text","text":%s}]}`, s)
		},
		"mid-turn": func(s string) string {
			return entry(`"type":"attachment","attachment":{"type":"queued_command","prompt":%s}`, s)
		},
		"mid-turn, blocks": func(s string) string {
			return entry(`"type":"attachment","attachment":{"type":"queued_command","prompt":[{"type":"text","text":%s}]}`, s)
		},
		"codex": func(s string) string {
			return entry(`"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":%s}]}`, s)
		},
		"after a draft": func(s string) string { return userSaid("書きかけ " + s) },
		"the first message": func(s string) string {
			return userSaid(strings.Replace(s, "[board]", "[board] (Use pitboard -h and pitboard path without -s. Already linked.)", 1))
		},
	} {
		t.Run(name, func(t *testing.T) {
			st := nudgeBoard(t)
			line := comment(t, st, "どうする？")
			wantHold(t, "queued", transcript(t, queued(line)), false)
			if _, err := os.Stat(filepath.Join(st.Dir, "ai.jsonl")); !os.IsNotExist(err) {
				t.Errorf("ai.jsonl written: %v", err)
			}
			in := transcript(t, queued(line), given(line))
			wantHold(t, "handed over", in, true)
			wantHold(t, "again", in, false)
			if got := stops(st); got != "stop 2" {
				t.Errorf("records: %s", got)
			}
		})
	}
}

// A row written while the send is unread leaves no pass for it.
func TestNudgeNoPassWhileUnread(t *testing.T) {
	st := nudgeBoard(t)
	line := comment(t, st, "どうする？")
	if out, err := runOut(t, "set", "hook", "state=doing", "-q"); err != nil {
		t.Fatal(err, out)
	}
	wantHold(t, "unread", transcript(t, queued(line)), false)
	if got := stops(st); got != "" {
		t.Errorf("records: %s", got)
	}
	wantHold(t, "handed over", transcript(t, userSaid(line)), false) // the row counts
	if got := stops(st); got != "pass 2" {
		t.Errorf("records: %s", got)
	}
}

// What is not the person's message handed to the AI does not count, nor
// does a transcript that cannot be read.
func TestNudgeNotHandedOver(t *testing.T) {
	st := nudgeBoard(t)
	line := comment(t, st, "どうする？")
	old := strings.Replace(userSaid(line), time.Now().UTC().Format("2006-"), "2001-", 1)
	for name, in := range map[string]string{
		"no path":     "{}",
		"null":        `{"transcript_path": null}`,
		"not a path":  `{"transcript_path": 3}`,
		"not JSON":    "x",
		"no file":     `{"transcript_path": "/nonexistent/t.jsonl"}`,
		"a directory": `{"transcript_path": "/"}`,
		"empty":       transcript(t),
		"broken":      transcript(t, "[board] thought 1: x\n", `{"type":"user","message":"[board] thought 1: x"}`+"\n", "\x00\n"),
		"isMeta":      transcript(t, entry(`"type":"user","isMeta":true,"message":{"content":%s}`, line)),
		"tool result": transcript(t, entry(`"type":"user","message":{"content":[{"type":"tool_result","content":%s,"text":%s}]}`, line, line)),
		"the AI":      transcript(t, entry(`"type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":%s}]}`, line)),
		"no head":     transcript(t, userSaid("thought 1: どうする？")),
		"before it":   transcript(t, old),
		"no time":     transcript(t, `{"type":"user","message":{"content":"[board] thought 1: x"}}`+"\n"),
	} {
		wantHold(t, name, in, false)
	}
	if got := stops(st); got != "" {
		t.Errorf("records: %s", got)
	}
	wantHold(t, "handed over", transcript(t, userSaid(line)), true)
}

// The numbers are read whole, and only where a thought is told: not in the
// reminder, which names earlier sends' thoughts too.
func TestNudgeThoughtNumbers(t *testing.T) {
	st := nudgeBoard(t)
	line := comment(t, st, "one") // thought 1
	for name, s := range map[string]string{
		"longer":   "[board] thought 12: x",
		"reminder": "[board] (AI: then settle thoughts 1 with pitboard) / answer to \"Push?\": ok",
		"edit":     "[board] edit thought 1: x",
		"retract":  "[board] retract thought 1: x",
	} {
		wantHold(t, name, transcript(t, userSaid(s)), false)
	}
	wantHold(t, "itself", transcript(t, userSaid(line)), true)
}

// An edit is read when the edit is told, not when the thought was, even
// when the thought's own message is handed over after the edit was written.
func TestNudgeEdit(t *testing.T) {
	st := nudgeBoard(t)
	first := comment(t, st, "one")
	wantHold(t, "thought", transcript(t, userSaid(first)), true)
	st.Append(board.Event{Op: "edit", Thought: 1, Text: "uno"})
	edit := typeSend(t, st)
	wantHold(t, "edit unread", transcript(t, userSaid(first), queued(edit)), false)
	wantHold(t, "edit read", transcript(t, userSaid(first), userSaid(edit)), true)
	if got := stops(st); got != "stop 2, stop 4" {
		t.Errorf("records: %s", got)
	}
}

// A very long line is read over, and one cut at its start or end skipped.
func TestNudgeLongAndCutLines(t *testing.T) {
	st := nudgeBoard(t)
	line := comment(t, st, "どうする？")
	long := entry(`"type":"user","message":{"content":[{"type":"tool_result","content":%s}]}`, strings.Repeat("[board] x", 600_000))
	said := userSaid(line)
	wantHold(t, "cut at the end", transcript(t, long, said[:len(said)-5]), false)
	// 16 MB and more before it: only the end is read, from inside a line.
	wantHold(t, "handed over", transcript(t, long, long, long, long, said, long, said[:20]), true)
}

// With the latest send unread, one read before it and not answered is
// still asked about; the latest, once read, is too.
func TestNudgeEarlierSendRead(t *testing.T) {
	st := nudgeBoard(t)
	first := comment(t, st, "one")  // send 2
	second := comment(t, st, "two") // send 4
	wantHold(t, "both queued", transcript(t, queued(first), queued(second)), false)
	in := transcript(t, userSaid(first), queued(second))
	wantHold(t, "first read", in, true)
	wantHold(t, "first read, again", in, false)
	wantHold(t, "second read", transcript(t, userSaid(first), userSaid(second)), true)
	if got := stops(st); got != "stop 2, stop 4" {
		t.Errorf("records: %s", got)
	}
}

// A send read with 'changes' after the latest typed one needs no
// transcript, and the typed one before it is not gone back to. One before
// the latest typed send does: how it was delivered is not known.
func TestNudgeChangesAndTyped(t *testing.T) {
	changes := func(st *board.Store, text string) {
		t.Helper()
		st.Append(board.Event{Op: "thought", Text: text})
		sendAll(st)
		if _, err := st.Changes(); err != nil {
			t.Fatal(err)
		}
	}
	st := nudgeBoard(t)
	first := comment(t, st, "one") // 2
	changes(st, "two")             // 4
	wantHold(t, "changes", transcript(t, queued(first)), true)
	wantHold(t, "the typed one before it", transcript(t, userSaid(first)), false)
	changes(st, "three")            // 6
	third := comment(t, st, "four") // 8
	wantHold(t, "typed after changes", transcript(t, userSaid(first), queued(third)), false)
	wantHold(t, "handed over", transcript(t, userSaid(first), userSaid(third)), true)
	if got := stops(st); got != "stop 4, stop 8" {
		t.Errorf("records: %s", got)
	}
}

// A send nobody had read goes with the next typed one: it is not read
// before that is.
func TestNudgeTypedBringsAnEarlierSend(t *testing.T) {
	st := nudgeBoard(t)
	st.Append(board.Event{Op: "thought", Text: "one"})
	sendAll(st) // 2, not delivered
	line := comment(t, st, "two")
	wantHold(t, "queued", transcript(t, queued(line)), false)
	in := transcript(t, userSaid(line))
	wantHold(t, "handed over", in, true)
	wantHold(t, "again", in, false)
	if got := stops(st); got != "stop 4" {
		t.Errorf("records: %s", got)
	}
}

// The person acts while the text is typed: the send is not delivered, and
// a later typed one brings what it held. It is judged by its thoughts.
func TestNudgeSendNotDelivered(t *testing.T) {
	st := nudgeBoard(t)
	st.Append(board.Event{Op: "thought", Text: "one"})
	typed := st.Preview()
	first := board.TypedLine(st, typed)
	st.Append(board.Event{Op: "thought", Text: "two"})
	if ok, err := st.SendTyped(board.SendTime(), typed); ok || err != nil { // 3
		t.Fatalf("typed: %v %v", ok, err)
	}
	st.Append(board.Event{Op: "react", ID: "unit", Value: "a", Option: "セッションごと"})
	second := typeSend(t, st) // 5
	wantHold(t, "queued", transcript(t, queued(first), queued(second)), false)
	in := transcript(t, userSaid(second))
	wantHold(t, "handed over", in, true)
	wantHold(t, "again", in, false)
	if got := stops(st); got != "stop 3" {
		t.Errorf("records: %s", got)
	}
}

// A send already asked about stays read when the transcript no longer
// shows it: an older one is not asked about in its place.
func TestNudgeAskedStaysRead(t *testing.T) {
	st := nudgeBoard(t)
	first := comment(t, st, "one")
	second := comment(t, st, "two")
	wantHold(t, "handed over", transcript(t, userSaid(first), userSaid(second)), true)
	wantHold(t, "gone from the transcript", transcript(t, userSaid(first)), false)
	if got := stops(st); got != "stop 4" {
		t.Errorf("records: %s", got)
	}
}

// Answered after it was handed over (a row, or report.md rewritten): a
// pass. With the next send unread, only the one read is recorded.
func TestNudgeAnswered(t *testing.T) {
	st := nudgeBoard(t)
	row := func() {
		t.Helper()
		if out, err := runOut(t, "set", "hook", "state=doing", "-q"); err != nil {
			t.Fatal(err, out)
		}
	}
	first := comment(t, st, "one") // 2
	row()
	second := comment(t, st, "two") // 4
	in := transcript(t, userSaid(first), queued(second))
	wantHold(t, "answered, the next unread", in, false)
	if got := stops(st); got != "pass 2" {
		t.Errorf("records: %s", got)
	}
	wantHold(t, "again", in, false)
	wantHold(t, "the next read", transcript(t, userSaid(first), userSaid(second)), true)
	third := comment(t, st, "three") // 6
	later := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(st.ReportPath(), later, later); err != nil {
		t.Fatal(err)
	}
	wantHold(t, "report.md rewritten", transcript(t, userSaid(third)), false)
	if got := stops(st); got != "pass 2, stop 4, pass 6" {
		t.Errorf("records: %s", got)
	}
}

// A later send of an answer only does not hide the comment before it, and
// its reminder naming the comment is not the comment.
func TestNudgeThenAnAnswerOnly(t *testing.T) {
	st := nudgeBoard(t)
	first := comment(t, st, "one") // 2
	st.Append(board.Event{Op: "react", ID: "unit", Value: "a", Option: "セッションごと"})
	answer := typeSend(t, st) // 4
	if !strings.Contains(answer, "settle thoughts 1 ") {
		t.Fatalf("no reminder: %s", answer)
	}
	wantHold(t, "the reminder", transcript(t, queued(first), userSaid(answer)), false)
	in := transcript(t, userSaid(first), queued(answer))
	wantHold(t, "handed over", in, true)
	wantHold(t, "again", in, false)
	if got := stops(st); got != "stop 2" {
		t.Errorf("records: %s", got)
	}
}

// A comment edited before it is sent is told as a thought; one whose time
// cannot be read never counts as handed over.
func TestNudgeEditedBeforeSentAndBadTime(t *testing.T) {
	st := nudgeBoard(t)
	st.Append(board.Event{Op: "thought", Text: "one"})
	st.Append(board.Event{Op: "edit", Thought: 1, Text: "uno"})
	line := typeSend(t, st)
	wantHold(t, "edited", transcript(t, userSaid(line)), true)
	st.Append(board.Event{Op: "thought", Text: "two", T: "x"})
	line = typeSend(t, st)
	wantHold(t, "bad time", transcript(t, userSaid(line)), false)
}

// Already continued by a Stop hook: nothing, handed over or not.
func TestNudgeStopHookActive(t *testing.T) {
	st := nudgeBoard(t)
	in := transcript(t, userSaid(comment(t, st, "one")))
	wantHold(t, "active", strings.Replace(in, "{", `{"stop_hook_active":true,`, 1), false)
	if got := stops(st); got != "" {
		t.Errorf("records: %s", got)
	}
	wantHold(t, "not active", in, true)
}
