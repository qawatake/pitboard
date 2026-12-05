package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/qawatake/pitboard/internal/board"
)

// The SessionStart hook hands the head of the session id (8 characters) to
// the AI's later commands: it appends an export line to $CLAUDE_ENV_FILE,
// keeping what other hooks wrote there. A /clear or resume appends the new
// head after it. A board made under that head is found by the other hooks.
func TestSessionStartHookExportsTheID(t *testing.T) {
	const id = "0a1b2c3d-4e5f-6789-abcd-ef0123456789"
	env := filepath.Join(t.TempDir(), "env.sh")
	os.WriteFile(env, []byte("export OTHER=1\n"), 0o644)
	t.Setenv("CLAUDE_ENV_FILE", env)
	dir := t.TempDir() // no board anywhere: the id is set all the same
	if got := runHook(t, "session-start", hookInput(dir, id, "")); got != "" {
		t.Errorf("output %q", got)
	}
	runHook(t, "session-start", hookInput(dir, "ffffffff-0000", ""))
	b, _ := os.ReadFile(env)
	if want := "export OTHER=1\nexport PITBOARD_SESSION=0a1b2c3d\nexport PITBOARD_SESSION=ffffffff\n"; string(b) != want {
		t.Errorf("env file:\n%s", b)
	}
	if _, err := os.Stat(filepath.Join(dir, ".pitboard")); err == nil {
		t.Error("made a .pitboard/")
	}
	// The board 'path' makes under the head is the one the hooks find.
	t.Chdir(dir)
	t.Setenv("PITBOARD_SESSION", "0a1b2c3d")
	var out strings.Builder
	if err := run([]string{"path"}, &out); err != nil {
		t.Fatal(err)
	}
	st := board.Open(dir, "0a1b2c3d")
	if strings.TrimSpace(out.String()) != st.ReportPath() {
		t.Fatalf("path %q", out.String())
	}
	st.Append(board.Event{Op: "thought", Text: "found"})
	sendAll(st)
	if got := runHook(t, "post-tool", hookInput(dir, id, "")); !strings.Contains(got, "found") {
		t.Errorf("the hook did not find the board: %q", got)
	}
	// A short id is written whole.
	runHook(t, "session-start", hookInput(dir, "abc", ""))
	if b, _ := os.ReadFile(env); !strings.HasSuffix(string(b), "export PITBOARD_SESSION=abc\n") {
		t.Errorf("short id: %q", b)
	}
}

// Without $CLAUDE_ENV_FILE, inside a subagent, or with an id that is not
// a session name, it writes nothing.
func TestSessionStartHookWritesNothingElse(t *testing.T) {
	env := filepath.Join(t.TempDir(), "env.sh")
	t.Setenv("CLAUDE_ENV_FILE", env)
	dir := t.TempDir()
	for _, in := range []string{
		hookInput(dir, "x", `"agent_id":"a1"`),
		hookInput(dir, "../x", ""),
		hookInput(dir, "a b", ""),
		"not json",
	} {
		runHook(t, "session-start", in)
	}
	if _, err := os.Stat(env); err == nil {
		b, _ := os.ReadFile(env)
		t.Errorf("wrote %q", b)
	}
	t.Setenv("CLAUDE_ENV_FILE", "")
	if got := runHook(t, "session-start", hookInput(dir, "abc", "")); got != "" {
		t.Errorf("output %q", got)
	}
}

// $PITBOARD_SESSION (or -s) holding the whole id finds a board named by its
// head, and makes a new board under the whole id when there is none.
func TestWholeIDFindsBoardByHead(t *testing.T) {
	const id = "0a1b2c3d-4e5f-6789-abcd-ef0123456789"
	base := t.TempDir()
	t.Chdir(base)
	t.Setenv("PITBOARD_SESSION", id)
	var out strings.Builder
	if err := run([]string{"path"}, &out); err != nil {
		t.Fatal(err)
	}
	if want := board.Open(base, id).ReportPath(); strings.TrimSpace(out.String()) != want {
		t.Errorf("new board at %q, want %q", out.String(), want)
	}

	base = t.TempDir()
	t.Chdir(base)
	head := board.Open(base, "0a1b2c3d")
	os.MkdirAll(head.Dir, 0o755)
	out.Reset()
	if err := run([]string{"path"}, &out); err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(out.String()) != head.ReportPath() {
		t.Errorf("found %q, want the head's board %q", out.String(), head.ReportPath())
	}
}
