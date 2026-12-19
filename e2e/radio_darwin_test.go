package e2e_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRadioNewBoard(t *testing.T) {
	s := newSandbox(t)
	s.env["PITBOARD_SESSION"] = "parent"
	s.env["CODEX_THREAD_ID"] = "parent-thread"
	got := s.mustRun("radio", "--new-board", "topic", "--", "sh", "-ec", `
		test "$PITBOARD_SESSION" = topic
		test -z "$CODEX_THREAD_ID"
		test -S "$PITBOARD_RADIO"
		test "$(cat .pitboard/topic/radio)" = "$PITBOARD_RADIO"
		"$1" path
		"$1" link
		"$1" -s other path >/dev/null 2>&1
		if "$1" -s other link 2>/dev/null; then exit 1; fi
	`, "sh", bin)
	if !strings.Contains(got, filepath.Join(s.dir, ".pitboard/topic/report.md")) {
		t.Fatal(got)
	}
	if _, err := os.Stat(filepath.Join(s.dir, ".pitboard/other/radio")); !os.IsNotExist(err) {
		t.Fatalf("other board linked: %v", err)
	}
	// Without the option, inherit the environment and leave linking to the child.
	s.mustRun("radio", "--", "sh", "-ec", `
		test "$PITBOARD_SESSION" = parent
		test "$CODEX_THREAD_ID" = parent-thread
		test ! -e .pitboard/parent
	`)
}

func TestRadioNewBoardRefusesReuse(t *testing.T) {
	s := newSandbox(t)
	old := s.session("existing123")
	link := filepath.Join(old.dir, "radio")
	writeFile(t, link, "previous")
	for _, id := range []string{"existing123", "existing", "existing123456", "../escape", ""} {
		if r := s.run("radio", "--new-board", id, "--", "sh", "-c", "exit 0"); r.code == 0 {
			t.Fatalf("accepted %q", id)
		}
	}
	if b, err := os.ReadFile(link); err != nil || string(b) != "previous" {
		t.Fatalf("changed old link: %q %v", b, err)
	}
}

func TestRadioNewBoardFailedExec(t *testing.T) {
	s := newSandbox(t)
	if r := s.run("radio", "--new-board", "topic", "--", "missing-command"); r.code == 0 {
		t.Fatal("expected failed exec")
	}
	root := filepath.Join(s.dir, ".pitboard")
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("board root left behind: %v", err)
	}
	if err := os.Symlink(s.home, root); err != nil {
		t.Fatal(err)
	}
	if r := s.run("radio", "--new-board", "topic", "--", "sh", "-c", "exit 0"); r.code == 0 {
		t.Fatal("followed .pitboard symlink")
	}
}
