package viewer

import (
	"os"
	"strings"
	"testing"
)

func reportFindApp(t *testing.T) *app {
	t.Helper()
	st := testStore(t)
	if err := os.WriteFile(st.ReportPath(), []byte(`<Title>Report</Title>
<Item id="first">Alpha 日本語</Item>
<Fold id="outer" title="Outer">
<Fold id="inner" title="Inner">
<Item id="second">日本語 **ALPHA**
本文のみ
</Item>
</Fold>
</Fold>
<Item id="last">Alpha</Item>
`), 0644); err != nil {
		t.Fatal(err)
	}
	a := testApp(t, st)
	a.render()
	return a
}

func TestReportFind(t *testing.T) {
	a := reportFindApp(t)
	pv := a.top()
	typeKeys(a, "／ａｌＰｈａ 日本")
	if pv.cur != "first" {
		t.Fatal(pv.cur)
	}
	a.handle(key{name: "down"})
	a.render()
	if pv.cur != "second" || !pv.open["outer"] || !pv.open["inner"] || !pv.curShown {
		t.Fatalf("preview %s %v", pv.cur, pv.open)
	}
	a.handle(key{name: "ctrl+p"})
	if pv.cur != "first" || pv.open["outer"] {
		t.Fatalf("previous %s %v", pv.cur, pv.open)
	}
	a.handle(key{name: "enter"})
	for _, step := range []struct {
		key  rune
		want string
	}{{'n', "second"}, {'n', "first"}, {'N', "second"}} {
		typeKeys(a, string(step.key))
		if pv.cur != step.want || !pv.curShown {
			t.Fatalf("%c: %s, want %s on screen", step.key, pv.cur, step.want)
		}
	}
	if a.find != "" || !strings.Contains(hintLine(a), "esc 解除") {
		t.Fatal(hintLine(a))
	}
	a.handle(key{name: "esc"})
	if a.reportFind != "" || pv.cur != "second" || !pv.open["inner"] {
		t.Fatal("lost accepted jump")
	}
}

func TestReportFindCancel(t *testing.T) {
	a := reportFindApp(t)
	pv := a.top()
	pv.open["outer"] = true
	typeKeys(a, "/本文")
	if n := pv.nodeAt(pv.cur); n == nil || n.Title() != "本文のみ" {
		t.Fatalf("body: %s %v", pv.cur, pv.open)
	}
	typeKeys(a, "x")
	if !strings.Contains(plainLines(a.findLines()), "一致なし") {
		t.Fatal("no feedback")
	}
	a.handle(key{name: "backspace"})
	a.handle(key{name: "esc"})
	if pv.cur != "first" || pv.open["inner"] || pv.open["second"] || !pv.open["outer"] || a.finding != nil {
		t.Fatalf("cancel: %s %v", pv.cur, pv.open)
	}
}

func TestReportFindAskKeys(t *testing.T) {
	st := testStore(t)
	if err := os.WriteFile(st.ReportPath(), []byte(`<Ask id="ask">Choose
<Option key="n">No</Option>
<Option key="a">Yes</Option>
</Ask>`), 0644); err != nil {
		t.Fatal(err)
	}
	a := testApp(t, st)
	a.render()
	typeKeys(a, "/choose")
	a.handle(key{name: "enter"})
	a.render()
	a.handle(key{name: "enter"})
	a.render()
	wait(t, settleDelay*2)
	typeKeys(a, "n")
	if len(st.Events()) != 0 {
		t.Fatal("n answered during search")
	}
	a.handle(key{name: "esc"})
	wait(t, settleDelay*2)
	typeKeys(a, "n")
	if len(st.Events()) != 1 {
		t.Fatal("n did not answer after search")
	}
	typeKeys(a, "/choose")
	a.handle(key{name: "enter"})
	a.render()
	wait(t, settleDelay*2)
	a.handle(key{name: "esc"})
	if len(st.Events()) != 1 {
		t.Fatal("esc cleared the answer during search")
	}
}

func TestReportFindReload(t *testing.T) {
	st := testStore(t)
	a := testApp(t, st)
	a.render()
	typeKeys(a, "jk/needle")
	pv := a.top()
	if !a.finding.miss || pv.cur != "unit" {
		t.Fatal("expected a miss on the Ask")
	}
	update := func(title, item string) {
		t.Helper()
		src := `<Ask id="unit">` + title + `
<Option key="a">A</Option>
<Option key="b">B</Option>
</Ask>
<Item id="hook">` + item + `</Item>`
		if err := os.WriteFile(st.ReportPath(), []byte(src), 0644); err != nil {
			t.Fatal(err)
		}
		a.reload(pv)
		a.render()
	}
	update("ページの単位", "needle")
	if a.finding.miss || pv.cur != "hook" {
		t.Fatal("new match missed")
	}
	update("Different question", "needle")
	a.handle(key{name: "esc"})
	if pv.cur != "unit" || !pv.lock {
		t.Fatal("rewritten Ask not locked on return")
	}
	typeKeys(a, "/needle")
	update("Different question", "removed")
	if !a.finding.miss || pv.cur != "unit" {
		t.Fatal("stale preview")
	}
}

func TestReportFindTallCode(t *testing.T) {
	st := testStore(t)
	src := "<Item id=\"long\">Example\n<Code>\n" + strings.Repeat("line\n", 40) + "needle\n</Code>\n</Item>"
	if err := os.WriteFile(st.ReportPath(), []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	a := testApp(t, st)
	a.t.h = 8
	a.render()
	typeKeys(a, "/needle")
	a.handle(key{name: "enter"})
	for range 2 {
		ls, _ := screen(t, a)
		if s := strings.Join(ls[:len(ls)-1], "\n"); !strings.Contains(s, "needle") {
			t.Fatalf("match off screen:\n%s", s)
		}
		typeKeys(a, "n")
	}
}
