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

type sessionInfo struct {
	ID, Name, Dir, Board string
	BoardID              string `json:"board_id"`
	Attached             bool
	PID                  int
}

func (s *sandbox) spawn(name, script string) sessionInfo {
	s.t.Helper()
	var child sessionInfo
	raw := s.mustRun("spawn", "--json", "--name", name, "--", "sh", "-c", script)
	if err := json.Unmarshal([]byte(raw), &child); err != nil || child.ID == "" {
		s.t.Fatal(raw)
	}
	s.t.Cleanup(func() { s.run("kill", child.ID) })
	if child.BoardID == "" || child.BoardID == child.ID || child.Board != s.dir+"/.pitboard/"+child.BoardID {
		s.t.Fatal(raw)
	}
	return child
}

func TestSpawnFirstSend(t *testing.T) {
	s := detachedSandbox(t)
	s.env["PITBOARD_SESSION"] = "parent"
	parent := s.session("parent")
	parent.write(navReport)
	child := s.spawn("happy", `
		echo "$PITBOARD_SESSION" > env-id
		"$PB" path > report-path
		if "$PB" -s parent link; then echo stole-parent; fi
		echo confirm-first
		read line
		echo accepted-"$line"
		read line
		echo "$line" > received
		echo '<Title>first reply</Title>' > "$("$PB" path)"
		read line
		echo "$line" > again
		read line`)
	ss := s.session(child.BoardID)
	v := parent.view(100, 24)
	v.WaitFor("項目A")
	v.Keys("T")
	v.WaitFor("happy", "依頼できます")
	v.Keys("a")
	v.WaitFor("confirm-first")
	v.WaitGone("stole-parent")
	for f, want := range map[string]string{"env-id": child.BoardID, "report-path": ss.report} {
		if b, err := os.ReadFile(s.dir + "/" + f); err != nil || strings.TrimSpace(string(b)) != want {
			t.Fatalf("%s = %q %v, want %q", f, b, err, want)
		}
	}
	v.Type("yes\r")
	v.WaitFor("accepted-yes")
	v.Keys("ctrl+t")
	v.WaitFor("依頼できます")
	v.Keys("enter")
	v.WaitFor("m で依頼", "あなたの番")
	for i, f := range []string{"received", "again"} {
		v.Keys("m")
		v.WaitFor("宛先なしのコメント")
		v.Type("hello")
		v.Keys("enter")
		v.WaitFor("未送信 1")
		v.Keys("s")
		v.WaitFor("打ち込みました")
		v.WaitFor("first reply")
		v.Until("agent read input", func() bool {
			b, _ := os.ReadFile(s.dir + "/" + f)
			return strings.Contains(string(b), "hello")
		})
		b, err := os.ReadFile(s.dir + "/" + f)
		line := string(b)
		if err != nil || !strings.Contains(line, "[board]") || !strings.Contains(line, "hello") || strings.Contains(line, "pitboard path") != (i == 0) {
			t.Fatalf("send %d: %q %v", i, line, err)
		}
	}
	v.Keys("q")
	v.WaitFor("項目A")
	v.Quit()
}

func TestSpawnIsolation(t *testing.T) {
	s := detachedSandbox(t)
	s.session("parent")
	sub := s.dir + "/nested"
	if err := os.Mkdir(sub, 0700); err != nil {
		t.Fatal(err)
	}
	if r := s.run("spawn", "-C", sub, "--", "nonexistent-command"); r.code == 0 {
		t.Fatal(r)
	}
	if _, err := os.Stat(sub + "/.pitboard"); !os.IsNotExist(err) {
		t.Fatalf("failed spawn left a root hiding the parent board: %v", err)
	}
	var last string
	for i := 0; i < 2; i++ {
		var info sessionInfo
		data := s.mustRun("spawn", "--json", "-C", sub, "--name", "again", "--", "sh", "-c", "read line")
		if err := json.Unmarshal([]byte(data), &info); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.run("kill", info.ID) })
		if last == info.Board || info.Board != sub+"/.pitboard/"+info.BoardID {
			t.Fatal(data)
		}
		if last != "" {
			if _, err := os.Stat(last + "/report.md"); err != nil {
				t.Fatal(err)
			}
		}
		writeFile(t, info.Board+"/report.md", navReport)
		last = info.Board
		s.mustRun("kill", info.ID)
		for deadline := time.Now().Add(4 * time.Second); strings.Contains(s.mustRun("ps"), info.ID); {
			if time.Now().After(deadline) {
				t.Fatal("still running")
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
}

func TestSpawnEndedBeforeFirstSend(t *testing.T) {
	s := detachedSandbox(t)
	child := s.spawn("short", "read line")
	v := s.session(child.BoardID).view(100, 16)
	v.WaitFor("m で依頼")
	s.mustRun("kill", child.ID)
	v.WaitGone("m で依頼")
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

	start := func(name string) sessionInfo {
		child := s.spawn(name, "read line")
		s.session(child.BoardID).write(navReport)
		v.WaitFor(child.ID)
		return child
	}
	first := start("first123").ID
	v.WaitFor("> " + first)
	child := start("second123")
	second := child.ID
	v.WaitFor("> "+first, second)
	v.Keys("j")
	v.WaitFor("> " + second)
	third := start("third123").ID
	v.WaitFor("> "+second, third)
	s.session(child.BoardID).write(reactReport)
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
	child := s.spawn("child", "printf '\\033[32mmonitor-ready\\033[m'; read line")
	if child.Dir != s.dir || child.Name != "child" || child.PID <= 0 {
		t.Fatal(child)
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
	if got.ID != child.ID || got.Attached || got.BoardID != child.BoardID || got.Board != child.Board {
		t.Fatal(raw)
	}
}

func TestSpawnAndAttach(t *testing.T) {
	s := detachedSandbox(t)
	if r := s.run("spawn", "--", "nonexistent-command"); r.code == 0 {
		t.Fatal("reported success for missing command")
	}
	child := s.spawn("notes", "echo ready; while read line; do echo received-$line; stty size; done")
	id := child.ID
	ss := s.session(child.BoardID)
	ss.write(reactReport)
	if len(id) != 12 {
		t.Fatalf("unexpected id %q", id)
	}
	if r := s.run("spawn", "--name", "notes", "--", "echo", "oops"); r.code == 0 {
		t.Fatal("duplicate accepted")
	}
	v := s.view(90, 24, "attach", id[:8])
	v.WaitFor("ready")
	if ps := s.mustRun("ps"); !strings.Contains(ps, child.BoardID) || !strings.Contains(ps, "true") {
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
	v = s.view(100, 30, "attach", child.BoardID)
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
	v := from.view(100, 30)
	v.WaitFor("項目A")
	v.MoveTo("中の畳み")
	v.Keys("enter")
	v.WaitFor("項目E")
	v.MoveTo("項目E")
	v.Keys("m")
	v.WaitFor("宛先なしのコメント")
	v.Type("my draft")
	child := s.spawn("pitwall", "echo agent-screen; read line")
	s.session(child.BoardID).write(reactReport)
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

func TestSpawnHomeFindsNearerBoards(t *testing.T) {
	s := detachedSandbox(t)
	s.session("outer").write(navReport)
	s.dir += "/nested"
	if err := os.Mkdir(s.dir, 0700); err != nil {
		t.Fatal(err)
	}
	v := s.view(100, 16)
	v.WaitFor("outer")
	child := s.spawn("inner", "read line")
	s.session(child.BoardID).write("<Title>子の報告</Title>\n")
	v.WaitFor(child.ID)
	v.WaitGone("outer")
	s.mustRun("kill", child.ID)
	v.WaitFor(child.BoardID, "子の報告")
	v.WaitGone(child.ID)
	v.Quit()
}

func TestSpawnHome(t *testing.T) {
	s := detachedSandbox(t)
	saved := s.session("saved123")
	saved.write("<Title>以前の報告</Title>\n")
	child := s.spawn("happy", "echo ready-happy; read line")
	if ps, ls := s.mustRun("ps", "--json"), s.mustRun("ls", "--json"); ps != ls || !strings.Contains(ls, child.ID) {
		t.Fatalf("ps %q vs ls %q", ps, ls)
	}
	v := s.view(100, 20)
	v.WaitFor("> "+child.ID, "happy", "依頼できます", "以前の報告", "a 端末")
	if strings.Contains(v.Screen(), child.BoardID) {
		t.Fatal("same board twice", v.Screen())
	}
	v.Keys("a")
	v.WaitFor("ready-happy")
	v.Keys("ctrl+t")
	v.WaitFor("> " + child.ID)
	v.Keys("enter")
	v.WaitFor("m で依頼", "q 一覧へ")
	v.Keys("m")
	v.WaitFor("宛先なしのコメント")
	v.Type("draft")
	v.Keys("esc", "q")
	v.WaitFor("> " + child.ID)
	v.Keys("j")
	v.WaitFor("> saved123")
	other := s.spawn("next", "read line")
	v.WaitFor("> saved123", other.ID)
	v.Keys("k", "enter")
	v.WaitFor("m で依頼")
	v.Keys("m")
	v.WaitFor("draft")
	v.Keys("esc", "q")
	v.WaitFor("> " + child.ID)
	s.mustRun("kill", child.ID)
	v.WaitGone(child.ID)
	v.WaitFor("選択", child.BoardID)
	v.Keys("enter", "a")
	v.WaitFor("j / k でトピックを選択")
	v.Quit()
}
