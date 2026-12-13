package e2e_test

import (
	"os"
	"strings"
	"testing"
)

func detachedSandbox(t *testing.T) *sandbox {
	s := newSandbox(t)
	// Stay below the Unix socket path limit and isolate ps/kill from real sessions.
	dir, err := os.MkdirTemp("/tmp", "pb-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	s.env["TMPDIR"] = dir
	s.env["PB"] = bin
	return s
}

func TestSpawnAndAttach(t *testing.T) {
	s := detachedSandbox(t)
	ss := s.session("agent-123")
	ss.write(reactReport)
	if r := s.run("spawn", "--", "nonexistent-command"); r.code == 0 {
		t.Fatal("reported success for missing command")
	}
	id := strings.TrimSpace(s.mustRun("spawn", "--name", "notes", "-C", s.dir, "--", "sh", "-c",
		"\"$PB\" -s agent-123 link && echo ready; while read line; do echo received-$line; stty size; done"))
	if len(id) != 12 {
		t.Fatalf("unexpected id %q", id)
	}
	t.Cleanup(func() { s.run("kill", id) })
	if r := s.run("spawn", "--name", "notes", "--", "echo", "oops"); r.code == 0 {
		t.Fatal("duplicate accepted")
	}
	v := s.view(90, 24, "attach", id[:8])
	v.WaitFor("ready")
	if ps := s.mustRun("ps"); !strings.Contains(ps, "agent-123") || !strings.Contains(ps, "true") {
		t.Fatal(ps)
	}
	other := s.view(80, 20, "attach", "notes")
	if other.WaitExit() == 0 {
		t.Fatal("second writer accepted")
	}
	v.Type("hello\r")
	v.WaitFor("received-hello", "24 90")
	v.Type("\x1d")
	if v.WaitExit() != 0 {
		t.Fatal("detach failed")
	}
	board := ss.view(120, 30)
	board.WaitFor("最初の項目")
	board.Keys("m")
	board.WaitFor("宛先なしのコメント")
	board.Type("unattached")
	board.Keys("enter")
	board.WaitFor("未送信 1")
	board.Keys("s")
	board.WaitFor("打ち込みました")
	board.Quit()
	v = s.view(100, 30, "attach", "agent-123")
	v.WaitFor("received-hello", "received-[board]", "unattached")
	v.Resize(82, 22)
	v.Type("again\r")
	v.WaitFor("received-again", "22 82")
	s.mustRun("kill", "notes")
	v.WaitExit()
}

func TestShrinkAndLastFrame(t *testing.T) {
	s := detachedSandbox(t)
	id := strings.TrimSpace(s.mustRun("spawn", "--", "sh", "-c",
		"printf '\\033[35;1Happroval\\033[Hwaiting'; read line; echo final-result"))
	t.Cleanup(func() { s.run("kill", id) })
	v := s.view(120, 40, "attach", id)
	v.WaitFor("approval")
	v.Resize(90, 24)
	v.WaitGone("approval")
	v.Until("old screen saved", func() bool {
		return strings.Contains(s.run("capture", "--before-resize", id).stdout, "approval")
	})
	v.Type("finish\r")
	v.WaitExit()
	v.Until("final frame", func() bool { return strings.Contains(v.Raw(), "final-result") })
}
