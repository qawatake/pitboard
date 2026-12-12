package web

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/qawatake/pitboard/internal/board"
	"github.com/qawatake/pitboard/internal/page"
)

// The browser's board never types through ghostty: the server holds every
// session's board, so the pane next to it is no session's AI. The send is
// recorded and left to the hook or 'wait'.
func TestSendFromBrowserNeverTypesThroughGhostty(t *testing.T) {
	f := setup(t)
	var calls []string
	page.UseSendTarget(t, page.SendTarget{Command: "ghostty", Ghostty: page.Ghostty{
		Run: func(ctx context.Context, name string, args ...string) (string, error) {
			calls = append(calls, name)
			return "", nil
		},
	}})
	f.st.Append(board.Event{Op: "thought", Text: "a"})
	resp := f.req("POST", "/api/send", struct{}{}, nil)
	var sr Result
	json.NewDecoder(resp.Body).Decode(&sr)
	if !sr.OK || !strings.Contains(sr.Message, "ブラウザの board (pitboard serve) からは打ち込みません") || len(calls) != 0 {
		t.Errorf("send %+v, calls %q", sr, calls)
	}
	if lines, _ := f.st.Changes(); len(lines) != 1 {
		t.Errorf("not left for the hook or wait: %q", lines)
	}
}

// Nor through rex, for the same reason.
func TestSendFromBrowserNeverTypesThroughRex(t *testing.T) {
	f := setup(t)
	var calls []string
	page.UseSendTarget(t, page.SendTarget{Command: "rex", Rex: page.Rex{
		Program: "/bin/rex",
		Block:   "block:V",
		Run: func(ctx context.Context, name string, args ...string) (string, error) {
			calls = append(calls, name)
			return "", nil
		},
	}})
	f.st.Append(board.Event{Op: "thought", Text: "a"})
	resp := f.req("POST", "/api/send", struct{}{}, nil)
	var sr Result
	json.NewDecoder(resp.Body).Decode(&sr)
	if !sr.OK || !strings.Contains(sr.Message, "rex: ブラウザの board (pitboard serve) からは打ち込みません") || len(calls) != 0 {
		t.Errorf("send %+v, calls %q", sr, calls)
	}
}
