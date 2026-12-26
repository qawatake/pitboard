package board

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// What the radio types while the AI is in a turn waits in the AI's own
// queue: typed is not yet read. The AI's transcript (Claude Code's or
// Codex's, JSONL) says when it was handed over.

// transcriptTail is how much of a transcript's end is read: it can grow to
// many MB, and what was typed lately is near its end.
const transcriptTail = 16 << 20

// handed is a message from the board that the AI was given.
type handed struct {
	at   time.Time
	text string // from TypedHead on
}

// handedMessages is the messages from the board that the transcript at path
// shows as given to the AI. None when it cannot be read; a line that does
// not parse (cut, or of another shape) is skipped.
func handedMessages(path string) []handed {
	// Only a regular file: opening a pipe would wait.
	fi, err := os.Stat(path)
	if err != nil || !fi.Mode().IsRegular() {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	// From one byte before the tail, so that what is up to the first line
	// break is never a whole line.
	if start := fi.Size() - transcriptTail - 1; start >= 0 {
		if _, err := f.Seek(start, io.SeekStart); err != nil {
			return nil
		}
	}
	b, err := io.ReadAll(f)
	if err != nil {
		return nil
	}
	if fi.Size() > transcriptTail {
		_, b, _ = bytes.Cut(b, []byte("\n"))
	}
	var out []handed
	for line := range bytes.Lines(b) {
		if !bytes.Contains(line, []byte(TypedHead)) {
			continue
		}
		if h, ok := handedIn(line); ok {
			out = append(out, h)
		}
	}
	return out
}

// handedIn is the message from the board that a transcript's line gives the
// AI, if it does: one that starts a turn, or one taken from the queue in
// the middle of a turn. A line saying only that it was queued
// (queue-operation) does not, nor does a hook's own text (isMeta) or a
// tool's result.
func handedIn(line []byte) (handed, bool) {
	var e struct {
		Type      string    `json:"type"`
		Timestamp time.Time `json:"timestamp"`
		IsMeta    bool      `json:"isMeta"`
		Message   struct {
			Content json.RawMessage `json:"content"`
		} `json:"message"`
		Attachment struct {
			Type   string          `json:"type"`
			Prompt json.RawMessage `json:"prompt"`
		} `json:"attachment"`
		Payload struct {
			Type    string          `json:"type"`
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"payload"`
	}
	if json.Unmarshal(line, &e) != nil {
		return handed{}, false
	}
	var content json.RawMessage
	switch {
	case e.IsMeta:
	case e.Type == "user":
		content = e.Message.Content
	case e.Type == "attachment" && e.Attachment.Type == "queued_command":
		content = e.Attachment.Prompt // its timestamp is when it was queued
	case e.Type == "response_item" && e.Payload.Type == "message" && e.Payload.Role == "user": // Codex
		content = e.Payload.Content
	}
	// Not always at the start: a draft in the input box goes before it.
	text := contentText(content)
	i := strings.Index(text, TypedHead)
	if i < 0 {
		return handed{}, false
	}
	return handed{e.Timestamp, text[i:]}, true
}

// contentText is a message's text: a string, or blocks some of which have
// text (a tool's result does not count).
func contentText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocks) != nil {
		return ""
	}
	var parts []string
	for _, b := range blocks {
		if b.Type != "tool_result" && b.Text != "" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n")
}

// reTold finds the thoughts a typed line tells, as describeAs writes them.
// The numbers in its reminder ("settle thoughts 12 15") are not of this
// form: they may be of earlier sends.
var reTold = regexp.MustCompile(`\b(edit |retract |unretract )?thought (\d+)(?::| on )`)

// tells says whether h gives the AI e, a thought or an edit.
func (h handed) tells(e Event) bool {
	at, err := time.Parse(time.RFC3339Nano, e.T)
	if err != nil || h.at.Before(at) {
		return false
	}
	op, n := "", e.N
	if e.Op == "edit" {
		op, n = "edit ", e.Thought
	}
	for _, m := range reTold.FindAllStringSubmatch(h.text, -1) {
		if m[1] == op && m[2] == strconv.Itoa(n) {
			return true
		}
	}
	return false
}
