package board

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"time"
)

// The AI answers a thought on the board, with rows, and settles it with a
// short note. To tie the note to the answer, the rows the AI writes (new,
// set, ask, with -q or not) and removes (rm) are kept in the session's ai.jsonl,
// each with the number of the latest event when it was written. A settle
// then carries (Event.Rows) the rows written since the thought was
// delivered and since the settle before it: the viewer shows them under
// the note, as jumps. The same record tells the Stop hook (StopCheck)
// whether the AI wrote anything since the latest send that brought a
// thought.
//
// ai.jsonl is the AI's own, apart from events.jsonl: what is there is read
// as the person's input in many places.
//
//	row   id: a row written (new, set, ask)
//	rm    ids: rows removed
//	stop  send: the Stop hook held the AI back once for that send
//	pass  send: the Stop hook let the AI stop after that send: a later
//	      turn is not held back for it

// AIRecord is one line of ai.jsonl.
type AIRecord struct {
	At   int      `json:"at"` // the latest event in events.jsonl when written
	T    string   `json:"t"`
	Op   string   `json:"op"`
	ID   string   `json:"id,omitempty"`
	IDs  []string `json:"ids,omitempty"`
	Send int      `json:"send,omitempty"`
}

func (s *Store) aiPath() string { return filepath.Join(s.Dir, "ai.jsonl") }

// AIRecords is what ai.jsonl holds, oldest first.
func (s *Store) AIRecords() []AIRecord {
	b, err := os.ReadFile(s.aiPath())
	if err != nil {
		return nil
	}
	var out []AIRecord
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		var r AIRecord
		if json.Unmarshal(sc.Bytes(), &r) == nil && r.Op != "" {
			out = append(out, r)
		}
	}
	return out
}

// lastEventN is the number of the latest event (0: none).
func lastEventN(evs []Event) int {
	if len(evs) == 0 {
		return 0
	}
	return evs[len(evs)-1].N
}

// appendAI adds r to ai.jsonl, numbered after the latest event.
func (s *Store) appendAI(r AIRecord) error {
	if _, err := os.Stat(s.Dir); err != nil {
		return err
	}
	f, err := os.OpenFile(s.aiPath(), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	r.At = lastEventN(s.Events())
	if r.T == "" {
		r.T = time.Now().Format(time.RFC3339)
	}
	j, err := json.Marshal(r)
	if err != nil {
		return err
	}
	_, err = f.Write(append(j, '\n'))
	return err
}

// NoteRowWritten records that the AI wrote row id (new, set, ask).
func (s *Store) NoteRowWritten(id string) error {
	return s.appendAI(AIRecord{Op: "row", ID: id})
}

// NoteRowsRemoved records that the AI removed rows ids (rm).
func (s *Store) NoteRowsRemoved(ids []string) error {
	return s.appendAI(AIRecord{Op: "rm", IDs: ids})
}

// rowsSince is the rows written from event from on (records with At >=
// from), in the order first written, less those removed after.
func rowsSince(recs []AIRecord, from int) []string {
	var out []string
	for _, r := range recs {
		if r.At < from {
			continue
		}
		switch r.Op {
		case "row":
			if !slices.Contains(out, r.ID) {
				out = append(out, r.ID)
			}
		case "rm":
			out = slices.DeleteFunc(out, func(id string) bool { return slices.Contains(r.IDs, id) })
		}
	}
	return out
}

// deliveredAt is the number of the send that delivered thought n as it
// now reads (the first send after it and its latest edit; 0: not sent).
func deliveredAt(evs []Event, n int) int {
	last := n
	for _, e := range evs {
		if e.Op == "edit" && e.Thought == n {
			last = max(last, e.N)
		}
	}
	for _, e := range evs {
		if e.Op == "send" && e.N > last {
			return e.N
		}
	}
	return 0
}

// answerRows is the rows a settle of thought n made now ties to it: those
// its latest settle (still standing: not since edited) tied, then those
// written since the thought was delivered (or written, when not sent) and
// since the latest settle of any thought (the rows before it went with
// that one), less those removed since.
func answerRows(evs []Event, recs []AIRecord, n int) []string {
	from := max(deliveredAt(evs, n), n)
	var before []string
	lastSettle := 0
	for _, e := range evs {
		switch {
		case e.Op == "settle":
			lastSettle = e.N
			if e.Thought == n {
				before = e.Rows
			}
		case e.Op == "edit" && e.Thought == n:
			before = nil
		}
	}
	from = max(from, lastSettle)
	out := slices.Clone(before)
	// A row removed since the earlier settle is gone from its list too.
	for _, r := range recs {
		if r.At >= from && r.Op == "rm" {
			out = slices.DeleteFunc(out, func(id string) bool { return slices.Contains(r.IDs, id) })
		}
	}
	for _, id := range rowsSince(recs, from) {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// ---- the Stop hook ----

// StopNudge is what the Stop hook tells the AI when it holds it back.
const StopNudge = "pitboard: comments came from the board and you have not written a row since. " +
	"Write your answer on the board as a row (pitboard new / set / ask), " +
	"then settle the comments. If nothing needs writing, stop again: this is asked once."

// StopCheck says whether the AI, about to stop, should be held back once:
// the latest send delivered to it (up to what it has read) brought a
// thought, it has written no row since (ai.jsonl), and it was neither
// held back for that send nor let stop after it yet (a turn later than
// the one the send started is not held back for it). The hold, or the
// first stop let through after the send, is recorded.
func (s *Store) StopCheck() (bool, error) {
	evs := s.Events()
	seen := s.Seen()
	send, prev := 0, 0
	for _, e := range evs {
		if e.Op != "send" || e.N > seen {
			continue
		}
		if broughtThought(evs, prev, e.N) {
			send = e.N
		}
		prev = e.N
	}
	if send == 0 {
		return false, nil
	}
	wrote := false
	for _, r := range s.AIRecords() {
		if (r.Op == "stop" || r.Op == "pass") && r.Send == send {
			return false, nil
		}
		if r.Op == "row" && r.At >= send {
			wrote = true
		}
	}
	if wrote {
		return false, s.appendAI(AIRecord{Op: "pass", Send: send})
	}
	if err := s.appendAI(AIRecord{Op: "stop", Send: send}); err != nil {
		return false, err
	}
	return true, nil
}

// broughtThought says whether the send at n brought a thought (one written
// or rewritten since the send before, prev, and not taken back).
func broughtThought(evs []Event, prev, n int) bool {
	for _, e := range deliverable(evs, prev, n) {
		if e.Op == "thought" || e.Op == "edit" {
			return true
		}
	}
	return false
}
