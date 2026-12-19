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

// The right pane can win the race, even below another project's boards.
// Stand in for an AI that enables bracketed paste after a startup prompt.
func TestRadioNewBoardFirstSend(t *testing.T) {
	s := newSandbox(t)
	s.session("parent")
	dir := filepath.Join(s.dir, "work")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	right := s.viewIn(dir, 100, 16, "-s", "child")
	right.WaitFor("セッション child の報告はまだありません")
	left := s.viewIn(dir, 120, 16, "radio", "--new-board", "child", "--", "sh", "-ec", `
		echo starting
		read start
		printf '\033[?2004hready\n'
		IFS= read -r line
		printf '%s\n' "$line" > received
		read stop
	`)
	left.WaitFor("starting")
	right.WaitFor("m で最初の依頼を書く", "あなたの番")
	right.Keys("m")
	right.Type("hello")
	right.Keys("enter", "s")
	right.WaitFor("送っていません")
	left.Keys("enter")
	left.WaitFor("ready")
	right.Keys("s")
	pollFile(t, filepath.Join(dir, "received"), "first request", func(line string) bool {
		return strings.Contains(line, "[board]") && strings.Contains(line, "pitboard path") && strings.Contains(line, "hello")
	})
	right.WaitFor("AI の番")
	left.Keys("enter")
	if code := left.WaitExit(); code != 0 {
		t.Fatalf("radio exit %d", code)
	}
}
