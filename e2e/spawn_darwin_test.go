package e2e_test

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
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

func TestTopicWaitingForLink(t *testing.T) {
	s := detachedSandbox(t)
	from := s.session("from1234")
	from.write(navReport)
	to := s.session("pending1")
	to.write(reactReport)
	id := strings.TrimSpace(s.mustRun("spawn", "--name", "pending", "--", "sh", "-c",
		"echo confirm-first; read line; echo preparing; until [ -e ready ]; do sleep 0.1; done; \"$PB\" -s pending1 link; read line"))
	t.Cleanup(func() { s.run("kill", id) })
	v := from.view(100, 24)
	v.WaitFor("項目A")
	v.Keys("T")
	v.WaitFor("リンク待ち", "a で端末へ")
	v.Keys("enter")
	v.WaitFor("a で端末の確認画面")
	v.Keys("a")
	v.WaitFor("confirm-first")
	v.Type("yes\r")
	v.WaitFor("preparing")
	v.Keys("ctrl+t")
	v.WaitFor("リンク待ち")
	v.Keys("enter")
	v.WaitFor("a で端末の確認画面")
	writeFile(t, s.dir+"/ready", "")
	v.WaitFor("あなた待ち")
	v.WaitGone("リンク待ち")
	v.Keys("enter")
	v.WaitFor("最初の項目")
	v.Keys("q")
	v.WaitFor("項目A")
	v.Quit()
}

func TestLiveTopics(t *testing.T) {
	s := detachedSandbox(t)
	from := s.session("original")
	from.write(navReport)
	v := from.view(100, 24)
	v.WaitFor("項目A")
	v.Keys("T")
	v.WaitFor("起動中のトピックはありません")

	start := func(name string) string {
		ss := s.session(name)
		ss.write(navReport)
		id := strings.TrimSpace(s.mustRun("spawn", "--name", name, "--", "sh", "-c",
			"\"$PB\" -s \"$1\" link; read line", "sh", name))
		t.Cleanup(func() { s.run("kill", id) })
		v.WaitFor(id)
		return id
	}
	first := start("first123")
	v.WaitFor("> " + first)
	second := start("second123")
	v.WaitFor("> "+first, second)
	v.Keys("j")
	v.WaitFor("> " + second)
	third := start("third123")
	v.WaitFor("> "+second, third)
	s.session("second123").write(reactReport)
	v.WaitFor("あなた待ち", "未読")
	s.mustRun("kill", first)
	v.WaitGone(first)
	v.WaitFor("> " + second)
	s.mustRun("kill", second)
	v.WaitGone(second)
	v.WaitFor("選択", third)
	v.Keys("enter", "a", "j")
	v.WaitFor("> " + third)
	v.Keys("esc")
	v.WaitFor("項目A")
	v.Quit()
}

func TestPitwallMonitor(t *testing.T) {
	s := detachedSandbox(t)
	s.session("child123")
	type sessionInfo struct {
		ID, Name, Dir, Board string
		BoardID              string `json:"board_id"`
		Attached             bool
		PID                  int
	}
	var child sessionInfo
	created := s.mustRun("spawn", "--json", "--name", "child", "--", "sh", "-c",
		"\"$PB\" -s child123 link && printf '\\033[32mmonitor-ready\\033[m'; read line")
	if err := json.Unmarshal([]byte(created), &child); err != nil || child.ID == "" {
		t.Fatal(created)
	}
	t.Cleanup(func() { s.run("kill", child.ID) })
	if child.Dir != s.dir || child.Name != "child" || child.PID <= 0 {
		t.Fatal(created)
	}
	var screen struct{ ID, Text string }
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		raw := s.mustRun("capture", "--json", child.ID)
		if err := json.Unmarshal([]byte(raw), &screen); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(screen.Text, "monitor-ready") {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if screen.ID != child.ID || !strings.Contains(screen.Text, "monitor-ready") || strings.Contains(screen.Text, "\x1b") {
		t.Fatal(screen)
	}
	var list []sessionInfo
	raw := s.mustRun("ps", "--json")
	if err := json.Unmarshal([]byte(raw), &list); err != nil || len(list) != 1 {
		t.Fatal(raw)
	}
	got := list[0]
	if got.ID != child.ID || got.Attached || got.BoardID != "child123" || got.Board != s.dir+"/.pitboard/child123" {
		t.Fatal(raw)
	}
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
	v.WaitFor("received-hello", "23 90")
	v.WaitBottom("Ctrl+T  切り離す")
	before := len(v.Raw())
	v.Type("more\r")
	v.WaitFor("received-more")
	if update := v.Raw()[before:]; strings.Contains(update, "\x1b[2J") || strings.Contains(update, "received-hello") || !strings.Contains(update, "\x1b[?2026l") {
		t.Fatalf("unexpected repaint: %q", update)
	}
	v.Keys("ctrl+t")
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
	v.WaitFor("received-again", "21 82")
	v.WaitBottom("Ctrl+T  切り離す")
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

func TestTopicRoundTrip(t *testing.T) {
	s := detachedSandbox(t)
	from := s.session("start123")
	from.write(navReport)
	to := s.session("other456")
	to.write(reactReport)
	v := from.view(100, 30)
	v.WaitFor("項目A")
	v.MoveTo("中の畳み")
	v.Keys("enter")
	v.WaitFor("項目E")
	v.MoveTo("項目E")
	v.Keys("m")
	v.WaitFor("宛先なしのコメント")
	v.Type("my draft")
	id := strings.TrimSpace(s.mustRun("spawn", "--name", "pitwall", "--", "sh", "-c",
		"\"$PB\" -s other456 link && echo agent-screen; read line"))
	t.Cleanup(func() { s.run("kill", id) })
	v.Until("agent linked", func() bool { return strings.Contains(s.run("ps").stdout, "other456") })
	v.Type(" still typing")
	v.WaitFor("my draft still typing")
	v.Keys("esc")
	v.WaitGone("宛先なしのコメント")
	v.Keys("T")
	v.WaitFor("pitwall", "あなた待ち", "enter 報告")
	v.Keys("a")
	v.WaitFor("agent-screen")
	v.Keys("ctrl+t")
	v.WaitFor("enter 報告")
	v.Keys("enter")
	v.WaitFor("最初の項目")
	v.Keys("ctrl+t")
	v.WaitFor("agent-screen")
	v.WaitBottom("Ctrl+T  切り離す")
	v.Keys("ctrl+t")
	v.WaitFor("最初の項目")
	v.Keys("m")
	v.WaitFor("宛先なしのコメント")
	v.Type("second draft")
	v.Keys("esc")
	v.WaitGone("宛先なしのコメント")
	v.Keys("esc")
	v.WaitCursorOn("項目E")
	v.Keys("m")
	v.WaitFor("my draft still typing")
	v.Keys("esc")
	v.WaitGone("宛先なしのコメント")
	v.Keys("T")
	v.WaitFor("enter 報告")
	v.Keys("enter")
	v.WaitFor("最初の項目")
	v.Keys("m")
	v.WaitFor("second draft")
	v.Keys("esc")
	v.WaitGone("宛先なしのコメント")
	v.Keys("q")
	v.WaitCursorOn("項目E")
	v.Quit()
}
