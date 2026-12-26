package board

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/qawatake/pitboard/internal/report"
)

// A send can reach the AI as its own chat message: pitboard radio types
// what 'changes' would print into the AI's terminal. The AI then reads it
// as the person's words, not as a tool's output. Preview gives what to type before the send is recorded, and
// SendTyped records the send as delivered once it has been typed, so that
// neither 'changes' nor 'wait' delivers it again.

// Typed is what a send made now would deliver, ready to type.
type Typed struct {
	Lines   []string // what 'changes' would print, answers told as in a chat (see describeAs)
	Events  []int    // the numbers of the events it tells
	NeedsAI bool     // any of it asks something of the AI (see NeedsAI)
	// Unsettled is the thoughts delivered by an earlier send that the AI
	// has not settled at all (no --doing, --hold or --done since): it seems
	// to have forgotten them, and the typed line reminds it.
	Unsettled []int
	// Thoughts is the thoughts this send brings (written or rewritten).
	Thoughts []int
}

// Preview is what 'changes' would deliver if the person sent now. Nothing
// is recorded.
func (s *Store) Preview() Typed {
	evs := s.Events()
	seen := s.Seen()
	d := deliverable(evs, seen, noCut)
	t := Typed{Lines: compactAs(d, s.nodes(), s.imagePath, true), Events: numbers(d), NeedsAI: NeedsAI(d)}
	for _, e := range d {
		switch {
		case e.Op == "thought" && !slices.Contains(t.Thoughts, e.N):
			t.Thoughts = append(t.Thoughts, e.N)
		case e.Op == "edit" && !slices.Contains(t.Thoughts, e.Thought):
			t.Thoughts = append(t.Thoughts, e.Thought)
		}
	}
	for _, th := range Replay(evs, seen).Thoughts {
		if th.SettledState == "" && th.LastN <= seen {
			t.Unsettled = append(t.Unsettled, th.N)
		}
	}
	return t
}

// numbers is the numbers of evs.
func numbers(evs []Event) []int {
	out := make([]int, len(evs))
	for i, e := range evs {
		out[i] = e.N
	}
	return out
}

// SendTyped records a send at time t whose content (typed, as Preview gave
// it) has been typed into the AI's chat. If the send delivers the same
// events, it is marked delivered, as 'changes' would mark it; if the person
// did something meanwhile, it is not, and it goes as usual. delivered says
// which. The events are compared, not the lines: the AI rewriting a title
// in report.md while the text was being typed changes the lines, not what
// was delivered.
func (s *Store) SendTyped(t string, typed Typed) (delivered bool, err error) {
	err = s.locked(func(file *os.File, evs []Event) error {
		e := Event{Op: "send", T: t, N: 1}
		if len(evs) > 0 {
			e.N = evs[len(evs)-1].N + 1
		}
		now := numbers(deliverable(evs, s.Seen(), e.N))
		line, err := json.Marshal(e)
		if err != nil {
			return err
		}
		// The send comes first: seen never points past the last event.
		if _, err := file.Write(append(line, '\n')); err != nil {
			return err
		}
		if !slices.Equal(now, typed.Events) {
			return nil
		}
		delivered = true
		// Which send was typed, for the waiters (TypedSince); then seen.
		if err := writeFile(s.typedPath(), []byte(strconv.Itoa(e.N)+"\n")); err != nil {
			return err
		}
		return writeFile(s.SeenPath(), []byte(strconv.Itoa(e.N)+"\n"))
	})
	return delivered, err
}

// nodes is the report's parts, for the context 'changes' gives its lines.
func (s *Store) nodes() []*report.Node {
	b, err := os.ReadFile(s.ReportPath())
	if err != nil {
		return nil
	}
	nodes, _, _ := report.Parse(string(b))
	return nodes
}

// LastSend is the number of the latest send (0: none yet).
func (s *Store) LastSend() int { return lastSend(s.Events()) }

// typedPath holds the number of the latest send typed into the AI's chat
// (see SendTyped).
func (s *Store) typedPath() string { return filepath.Join(s.Dir, "typed") }

// TypedSince says whether the person has sent since the send numbered
// since, and the latest send was typed into the AI's chat and so delivered:
// a waiter then has nothing to deliver and ends, letting the AI's turn end
// so that the typed message is handed to it. (A send read with 'changes'
// meanwhile does not count: the waiter waits for the next one.)
func (s *Store) TypedSince(since int) bool {
	last := lastSend(s.Events())
	if last <= since || last > s.Seen() {
		return false
	}
	return s.lastTyped() == last
}

// lastTyped is the number of the latest send typed into the AI's chat (0:
// none).
func (s *Store) lastTyped() int {
	b, err := os.ReadFile(s.typedPath())
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	return n
}

// NeedsAI says whether any of evs asks something of the AI (hide and
// unhide do not; settle is the AI's own).
func NeedsAI(evs []Event) bool {
	for _, e := range evs {
		switch e.Op {
		case "hide", "unhide", "settle":
		default:
			return true
		}
	}
	return false
}

// TypedReminder begins a typed line that brings thoughts (see TypedLine):
// the thoughts' numbers, then the board's id.
const TypedReminder = "(AI: answer on the board as rows (pitboard new, set or ask), then settle thoughts %s with pitboard -s %s settle)"

// TypedHead starts what is typed into the AI's chat: it comes from the
// board.
const TypedHead = "[board]"

// TypedLine is what is typed into the AI's chat for typed: TypedHead, then
// its lines on one line, joined by " / ", as are the lines of a thought.
// Only the person's words and what they answer: a message of several lines
// reaches the AI as pasted text, which it does not take as the person's own
// words as surely. When it brings thoughts, or the AI left thoughts of
// earlier sends unsettled, a short reminder begins it: the answer
// goes on the board as rows (an AI answering in the chat alone leaves
// nothing on the board), then the thoughts are settled.
func TypedLine(st *Store, typed Typed) string {
	parts := typedParts(typed.Lines)
	// This send's thoughts first: past openMax, the older ones give way.
	u := slices.Clone(typed.Thoughts)
	for _, n := range typed.Unsettled {
		if !slices.Contains(u, n) {
			u = append(u, n)
		}
	}
	if len(u) > 0 {
		ns := make([]string, 0, min(len(u), openMax)+1)
		for _, n := range u[:min(len(u), openMax)] {
			ns = append(ns, strconv.Itoa(n))
		}
		if len(u) > openMax {
			ns = append(ns, "…")
		}
		// First: the radio tells that the AI took the line by its head
		// and its last characters (echoMarks), which must be the
		// person's words, not the same reminder every time.
		parts = append([]string{fmt.Sprintf(TypedReminder, strings.Join(ns, " "), ShortSession(st))}, parts...)
	}
	return TypedHead + " " + strings.Join(parts, " / ")
}

// typedParts is lines, each line of them trimmed, the empty ones dropped.
func typedParts(lines []string) []string {
	var parts []string
	for _, l := range lines {
		for _, p := range strings.Split(l, "\n") {
			if p = strings.Join(strings.Fields(p), " "); p != "" {
				parts = append(parts, p)
			}
		}
	}
	return parts
}

// SendTime is the time a send records, to the nanosecond: whose turn it is
// compares it with when the report was last written.
func SendTime() string { return time.Now().Format(time.RFC3339Nano) }
