package viewer

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// The scroll keys, in the forms terminals send them.
func TestScrollKeyParse(t *testing.T) {
	for in, want := range map[string]string{
		"\x1b[1;3A": "alt+up", "\x1b[1;3B": "alt+down", "\x1b[1;9B": "alt+down",
		"\x1b\x1b[A": "alt+up", "\x1b\x1b[B": "alt+down",
		"\x1b[5~": "pgup", "\x1b[6~": "pgdn", "\x19": "ctrl+y", "\x05": "ctrl+e",
		"\x04": "ctrl+d", "\x15": "ctrl+u", "\x1b[A": "up", "\x1b[B": "down",
	} {
		pasting := false
		k, n := parseKey([]byte(in), &pasting)
		if k.name != want || n != len(in) {
			t.Errorf("%q: %q (%d), want %q", in, k.name, n, want)
		}
		if scrollKey(k, 20) == 0 {
			t.Errorf("%q is no scroll key", want)
		}
	}
	// ctrl+n / ctrl+p stay the cursor's keys (↑ ↓ scroll).
	if k := imeFree(key{name: "ctrl+n"}); k.r != 'j' {
		t.Errorf("ctrl+n: %+v", k)
	}
}

// Alternate scroll (the wheel as ↑ ↓, no mouse capture) is asked for on
// entering, and the mode as it was is put back on leaving.
func TestAlternateScroll(t *testing.T) {
	if !strings.Contains(scrollOn, "\x1b[?1007h") || !strings.Contains(scrollOn, "\x1b[?1007s") || scrollOff != "\x1b[?1007r" {
		t.Errorf("scrollOn %q scrollOff %q", scrollOn, scrollOff)
	}
	for _, s := range []string{scrollOn, keysOn} {
		if strings.Contains(s, "?1000") || strings.Contains(s, "?1006") || strings.Contains(s, "?1002") {
			t.Errorf("the mouse is captured: %q", s)
		}
	}
}

// j keeps a quarter of the report's rows in view below the cursor's line
// (k, above it), except where the report ends; past the last stop, j goes
// on to the report's end.
func TestLookAhead(t *testing.T) {
	st := testStore(t)
	var b strings.Builder
	for i := range 60 {
		fmt.Fprintf(&b, "<Item id=\"i%d\">項目 %d</Item>\n", i, i)
	}
	os.WriteFile(st.ReportPath(), []byte(b.String()), 0o644)
	a := testApp(t, st)
	a.t.w, a.t.h = 80, 30
	wait(t, time.Hour)
	pv := a.top()
	a.render()
	scrolled := false
	for range 70 {
		a.handle(key{r: 'j'})
		a.render()
		if !pv.curShown {
			t.Fatalf("j: cursor %q off screen", pv.cur)
		}
		below := pv.top + pv.viewH - 1 - pv.curRow
		if below < pv.viewH/4 && !pv.atEnd {
			t.Fatalf("j onto %q: %d rows below it of %d", pv.cur, below, pv.viewH)
		}
		scrolled = scrolled || pv.top > 0
	}
	if !scrolled || pv.cur != "i59" || !pv.atEnd {
		t.Errorf("after j: cur %q top %d end %v", pv.cur, pv.top, pv.atEnd)
	}
	// At the report's head, the top right's line is its first (blank)
	// row: the screen starts at row 1 of the page.
	for range 70 {
		a.handle(key{r: 'k'})
		a.render()
		above := pv.curRow - pv.top
		if !pv.curShown || (above < pv.viewH/4 && pv.top > 1) {
			t.Fatalf("k onto %q: %d rows above it of %d (top %d)", pv.cur, above, pv.viewH, pv.top)
		}
	}
	if pv.top > 1 {
		t.Errorf("after k: top %d", pv.top)
	}
}

// The look-ahead gives way to a tall line: its head stays in view.
func TestLookAheadTallLine(t *testing.T) {
	for _, c := range []struct{ h, span, dir, above, below int }{
		{20, 1, 1, 1, 5},
		{20, 1, -1, 5, 1},
		{20, 1, 0, 1, 1},
		{20, 16, 1, 1, 3},
		{20, 16, -1, 3, 1},
		{20, 30, 1, 1, 1},
		{2, 1, 1, 1, 1},
	} {
		if above, below := lookAhead(c.h, c.span, c.dir); above != c.above || below != c.below {
			t.Errorf("lookAhead(%d, %d, %d) = %d, %d, want %d, %d", c.h, c.span, c.dir, above, below, c.above, c.below)
		}
	}
}

// Opening the line at the screen's foot brings what it holds into view
// below it, as j's look-ahead would.
func TestOpenShowsContents(t *testing.T) {
	st := testStore(t)
	var b strings.Builder
	for i := range 40 {
		fmt.Fprintf(&b, "<Item id=\"i%d\">項目 %d</Item>\n", i, i)
	}
	b.WriteString(richItem + "\n")
	for i := range 20 {
		fmt.Fprintf(&b, "<Item id=\"z%d\">後 %d</Item>\n", i, i)
	}
	os.WriteFile(st.ReportPath(), []byte(b.String()), 0o644)
	a := testApp(t, st)
	a.t.w, a.t.h = 80, 30
	wait(t, time.Hour)
	pv := a.top()
	a.render()
	pv.cur, pv.follow, pv.placed = "where", true, false
	a.render()
	if below := pv.top + pv.viewH - 1 - pv.curRow; below != 1 {
		t.Fatalf("set up: %d rows below", below)
	}
	a.handle(key{name: "enter"})
	a.render()
	if below := pv.top + pv.viewH - 1 - pv.curRow; !pv.curShown || below < pv.viewH/4 {
		t.Errorf("opened: %d rows below of %d", below, pv.viewH)
	}
	if ls, _ := screen(t, a); rowOf(ls, "おすすめは折衷") < 0 {
		t.Errorf("the contents are not on screen:\n%s", strings.Join(ls, "\n"))
	}
}
