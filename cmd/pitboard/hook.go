package main

import (
	"encoding/json"
	"io"
	"os"

	"github.com/qawatake/pitboard/internal/board"
	"github.com/qawatake/pitboard/internal/radio"
)

// runHook is 'pitboard hook NAME', run by the AI's tool (Claude Code,
// Codex) as a hook. Only nudge (a Stop hook) does something; any other
// gets nothing and no error. Older versions had hooks of their own, hook
// stop among them (run async, it waited for a send): settings that still
// run them must not hold the AI back. A hook never fails the AI's
// turn: whatever goes wrong, it lets it go on as without the hook.
func runHook(args []string, session string, in io.Reader, out io.Writer) error {
	if len(args) == 0 || args[0] != "nudge" {
		return nil
	}
	var input struct {
		StopHookActive bool   `json:"stop_hook_active"`
		TranscriptPath string `json:"transcript_path"`
	}
	if in != nil {
		b, _ := io.ReadAll(io.LimitReader(in, 1<<20))
		_ = json.Unmarshal(b, &input)
	}
	if input.StopHookActive {
		return nil // already held back once this turn
	}
	st := radioBoard(session)
	if st == nil {
		return nil
	}
	hold, err := st.StopCheck(input.TranscriptPath)
	if err != nil || !hold {
		return nil
	}
	return json.NewEncoder(out).Encode(map[string]string{"decision": "block", "reason": board.StopNudge})
}

// theAI says whether the hook runs for the AI the radio started (not for
// an agent that AI started, which inherits its environment). A variable
// for tests.
var theAI = radio.TheAI

// radioBoard is the board the AI runs with inside pitboard radio: the one
// named by session ($PITBOARD_SESSION or -s), or else the one linked to
// this radio ($PITBOARD_RADIO) among the boards found from here. Nil
// outside a radio, under an agent the radio's AI started, or when the
// board is not linked to it.
func radioBoard(session string) *board.Store {
	sock := os.Getenv(radio.Env)
	if sock == "" || !theAI(sock, os.Getpid()) {
		return nil
	}
	cwd, err := os.Getwd()
	if err != nil {
		return nil
	}
	linked := func(st *board.Store) *board.Store {
		if radio.Socket(st.Dir) == sock {
			return st
		}
		return nil
	}
	if session != "" {
		b, name, ok, err := board.Locate(cwd, session)
		if err != nil || !ok {
			return nil
		}
		return linked(board.Open(b, name))
	}
	base := board.Root(cwd)
	for _, name := range board.Sessions(base) {
		if st := linked(board.Open(base, name)); st != nil {
			return st
		}
	}
	return nil
}
