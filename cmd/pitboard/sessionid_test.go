package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/qawatake/pitboard/internal/board"
)

// The SessionStart hook hands the session id to the AI's later commands:
// it appends an export line to $CLAUDE_ENV_FILE, keeping what other hooks
// wrote there. A /clear or resume appends the new id after it.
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
	if want := "export OTHER=1\nexport PITBOARD_SESSION=" + id + "\nexport PITBOARD_SESSION=ffffffff-0000\n"; string(b) != want {
		t.Errorf("env file:\n%s", b)
	}
	if _, err := os.Stat(filepath.Join(dir, ".pitboard")); err == nil {
		t.Error("made a .pitboard/")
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

// $PITBOARD_SESSION holding the whole id finds a board named by its head
// (made before the hook was installed), and 'path' makes a new board under
// the whole id, the name the other hooks look for first.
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
