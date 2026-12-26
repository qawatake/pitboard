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
	return s.lockedAI(func([]AIRecord) (AIRecord, bool) { return r, true })
}

// lockedAI runs f with ai.jsonl locked and what it holds; the record f
// returns, when ok, is added (numbered after the latest event) before the
// lock is let go.
func (s *Store) lockedAI(f func(recs []AIRecord) (AIRecord, bool)) error {
	if _, err := os.Stat(s.Dir); err != nil {
		return err
	}
	file, err := os.OpenFile(s.aiPath(), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer file.Close()
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
	r, ok := f(s.AIRecords())
	if !ok {
		return nil
	}
	r.At = lastEventN(s.Events())
	if r.T == "" {
		r.T = time.Now().Format(time.RFC3339)
	}
	j, err := json.Marshal(r)
	if err != nil {
		return err
	}
	_, err = file.Write(append(j, '\n'))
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

// lastWritten is the number of thought n as it now reads: its latest edit
// not taken back, or the thought itself.
func lastWritten(evs []Event, undone map[int]Event, n int) int {
	last := n
	for _, e := range evs {
		if _, gone := undone[e.N]; !gone && e.Op == "edit" && e.Thought == n {
			last = max(last, e.N)
		}
	}
	return last
}

// deliveredAt is the number of the send that delivered thought n as it
// now reads (the first send after lastWritten; 0: not sent).
func deliveredAt(evs []Event, undone map[int]Event, n int) int {
	last := lastWritten(evs, undone, n)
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
	undone := undoneBy(evs)
	from := max(deliveredAt(evs, undone, n), lastWritten(evs, undone, n))
	var before []string
	lastSettle := 0
	for _, e := range evs {
		if _, gone := undone[e.N]; gone {
			continue
		}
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
// the latest send it has read that brought a thought (see readSend), it has
// written no row since (ai.jsonl), and it was neither held back for that
// send nor let stop after it yet (a turn later than the one the send
// started is not held back for it). The hold, or the first stop let through
// after the send, is recorded. transcript is the path of the AI's
// transcript ("": not known).
func (s *Store) StopCheck(transcript string) (bool, error) {
	evs := s.Events()
	send := s.readSend(evs, transcript)
	if send == 0 {
		return false, nil
	}
	// A rewrite of report.md (the Edit tool, not a row command) is
	// writing too: it shows in report.md's time, a second after the send
	// at least (a send's time may be in whole seconds).
	sentAt := time.Time{}
	for _, e := range evs {
		if e.N == send {
			sentAt, _ = time.Parse(time.RFC3339Nano, e.T)
		}
	}
	rewritten := false
	if fi, err := os.Stat(s.ReportPath()); err == nil && !sentAt.IsZero() && fi.ModTime().Truncate(time.Second).After(sentAt.Truncate(time.Second)) {
		rewritten = true
	}
	hold := false
	// Two hooks at once (the same entry twice) must not both hold.
	err := s.lockedAI(func(recs []AIRecord) (AIRecord, bool) {
		wrote := rewritten
		for _, r := range recs {
			if (r.Op == "stop" || r.Op == "pass") && r.Send == send {
				return AIRecord{}, false
			}
			if r.Op == "row" && r.At >= send {
				wrote = true
			}
		}
		if wrote {
			return AIRecord{Op: "pass", Send: send}, true
		}
		hold = true
		return AIRecord{Op: "stop", Send: send}, true
	})
	return hold && err == nil, err
}

// readSend is the latest send that brought a thought and that the AI has
// read (0: none). One after the latest typed send was read with 'changes'
// or 'wait', by the AI itself. One up to it may have been typed into the
// AI's chat (only the latest typed one is known) and still wait in its
// queue: it is read once the transcript shows a thought of it handed over.
// A send with a stop recorded was read, whatever the transcript shows now:
// none before it is looked at.
func (s *Store) readSend(evs []Event, transcript string) int {
	seen, lastTyped := s.Seen(), s.lastTyped()
	type delivery struct {
		send     int
		thoughts []Event
	}
	var ds []delivery
	prev := 0
	for _, e := range evs {
		if e.Op != "send" || e.N > seen {
			continue
		}
		if ts := broughtThoughts(evs, prev, e.N); len(ts) > 0 {
			ds = append(ds, delivery{e.N, ts})
		}
		prev = e.N
	}
	recorded := map[int]bool{}
	for _, r := range s.AIRecords() {
		if r.Op == "stop" || r.Op == "pass" {
			recorded[r.Send] = true
		}
	}
	var msgs []handed
	loaded := false
	for _, d := range slices.Backward(ds) {
		if d.send > lastTyped || recorded[d.send] {
			return d.send
		}
		if !loaded {
			msgs, loaded = handedMessages(transcript), true
		}
		for _, h := range msgs {
			if slices.ContainsFunc(d.thoughts, h.tells) {
				return d.send
			}
		}
	}
	return 0
}

// broughtThoughts is the thoughts the send at n brought (written or
// rewritten since the send before, prev, and not taken back).
func broughtThoughts(evs []Event, prev, n int) []Event {
	return slices.DeleteFunc(deliverable(evs, prev, n), func(e Event) bool {
		return e.Op != "thought" && e.Op != "edit"
	})
}
