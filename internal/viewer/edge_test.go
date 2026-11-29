package viewer

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// G goes to the report's last line, the page scrolled to its end; g g to
// its title, the page at its top (the pinned notice is not gone to). Both
// are remembered for g -, and the line waits settleDelay as after g.
func TestEdges(t *testing.T) {
	st := testStore(t)
	os.WriteFile(st.ReportPath(), []byte(jumpReport()), 0o644)
	a := testApp(t, st)
	a.t.w, a.t.h = 80, 24
	pv := a.top()
	a.render()
	a.handle(key{r: 'j'})
	a.render()
	start := pv.cur
	keys := pv.navKeys()
	last := keys[len(keys)-1]

	a.handle(key{r: 'G'})
	ls, _ := screen(t, a)
	if pv.cur != last || !pv.atEnd || !pv.curShown {
		t.Fatalf("G: cur %q (want %q) atEnd %v shown %v\n%s", pv.cur, last, pv.atEnd, pv.curShown, strings.Join(ls, "\n"))
	}
	if !pv.settling() {
		t.Error("not settling after G")
	}
	if rowOf(ls, "決まったこと") < 0 || rowOf(ls, "あなたへ") >= 0 {
		t.Errorf("G did not scroll to the end:\n%s", strings.Join(ls, "\n"))
	}
	if !strings.HasPrefix(ls[0], " ") && !strings.Contains(ls[0], "お知らせ") {
		t.Errorf("the notice is not pinned: %q", ls[0])
	}
	// Again: already there, nothing (not remembered twice).
	n := len(pv.back)
	a.handle(key{r: 'G'})
	a.render()
	if len(pv.back) != n {
		t.Errorf("G at the end remembered again: %d -> %d", n, len(pv.back))
	}

	a.handle(key{r: 'g'})
	if !a.jumping {
		t.Fatal("g did not wait")
	}
	if hints := plainLines(a.bottomLines(0)); !strings.HasSuffix(strings.TrimRight(hints, " \n"), "g 先頭") {
		t.Errorf("hints %q", hints)
	}
	a.handle(key{r: 'g'})
	ls, _ = screen(t, a)
	if a.jumping || pv.cur != "t1:題" || pv.top > 1 {
		t.Fatalf("g g: jumping %v cur %q top %d", a.jumping, pv.cur, pv.top)
	}
	if !pv.settling() {
		t.Error("not settling after g g")
	}
	if i := rowOf(ls, "題"); i < 0 || i > 3 {
		t.Errorf("the title is not at the top (%d):\n%s", i, strings.Join(ls, "\n"))
	}

	// g - comes back: to the last line, then to where G was pressed.
	a.handle(key{r: 'g'})
	a.handle(key{r: '-'})
	a.render()
	if pv.cur != last {
		t.Errorf("g - after g g: cur %q", pv.cur)
	}
	a.handle(key{r: 'g'})
	a.handle(key{r: '-'})
	a.render()
	if pv.cur != start {
		t.Errorf("g - after G: cur %q, want %q", pv.cur, start)
	}

	// Not on the comments screen: G does nothing there.
	a.handle(key{name: "tab"})
	a.render()
	before := len(pv.back)
	a.handle(key{r: 'G'})
	a.handle(key{name: "tab"})
	a.render()
	if pv.cur != start || len(pv.back) != before {
		t.Errorf("G on the comments screen: cur %q back %d", pv.cur, len(pv.back))
	}
}

// g waits even with nowhere to go but the top: the list is esc and g.
func TestTopWithNoPlaces(t *testing.T) {
	st := testStore(t)
	var b strings.Builder
	b.WriteString("<Title>題</Title>\n\n")
	for i := range 40 {
		fmt.Fprintf(&b, "<Item id=\"i%d\">項目 %d</Item>\n", i, i)
	}
	os.WriteFile(st.ReportPath(), []byte(b.String()), 0o644)
	a := testApp(t, st)
	a.t.w, a.t.h = 80, 24
	pv := a.top()
	a.render()
	a.handle(key{r: 'G'})
	a.render()
	if pv.cur != "i39" {
		t.Fatalf("G: cur %q", pv.cur)
	}
	a.handle(key{r: 'g'})
	if !a.jumping {
		t.Fatal("g did not wait with no place")
	}
	hints := plainLines(a.bottomLines(0))
	if !strings.Contains(hints, "esc やめる  - 戻る  g 先頭") {
		t.Errorf("hints %q", hints)
	}
	a.handle(key{r: 'g'})
	a.render()
	if pv.cur != "t1:題" || pv.top > 1 {
		t.Errorf("g g: cur %q top %d", pv.cur, pv.top)
	}
	// Again at the top: nothing, not remembered again.
	n := len(pv.back)
	a.handle(key{r: 'g'})
	a.handle(key{r: 'g'})
	if len(pv.back) != n {
		t.Errorf("g g at the top remembered again: %d -> %d", n, len(pv.back))
	}
}

// G on a last line taller than the screen shows its head (j reads down).
func TestBottomTallLine(t *testing.T) {
	st := testStore(t)
	var b strings.Builder
	b.WriteString("<Item id=\"a\">前の項目</Item>\n<Item id=\"b\">長い項目\n  <Code>\n")
	for i := range 60 {
		fmt.Fprintf(&b, "  中身の %d 行目\n", i)
	}
	b.WriteString("  </Code>\n</Item>\n")
	os.WriteFile(st.ReportPath(), []byte(b.String()), 0o644)
	a := testApp(t, st)
	a.t.w, a.t.h = 80, 24
	wait(t, time.Hour)
	pv := a.top()
	a.render()
	a.handle(key{r: 'j'})
	a.handle(key{name: "enter"}) // open b: its code block is the last line
	a.render()
	a.handle(key{r: 'k'})
	a.handle(key{r: 'k'})
	a.render()
	a.handle(key{r: 'G'})
	ls, _ := screen(t, a)
	if !pv.curShown || rowOf(ls, "中身の 0 行目") < 0 {
		t.Errorf("G: the head of the last line is not on screen (cur %q):\n%s", pv.cur, strings.Join(ls, "\n"))
	}
}

// The list while g waits gives g 先頭 up first when it does not fit.
func TestTopHintDropsFirst(t *testing.T) {
	st := testStore(t)
	os.WriteFile(st.ReportPath(), []byte(manyPlaces(30)), 0o644)
	a := testApp(t, st)
	a.t.w, a.t.h = 80, 24
	a.render()
	a.handle(key{r: 'g'})
	if hints := plainLines(a.bottomLines(0)); strings.Contains(hints, "先頭") || !strings.Contains(hints, "+") {
		t.Errorf("hints %q", hints)
	}
	a.handle(key{r: 'g'})
	if pv := a.top(); pv.cur != pv.navKeys()[0] {
		t.Errorf("g g with the hint left out: cur %q", pv.cur)
	}
}
