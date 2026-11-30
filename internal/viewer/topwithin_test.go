package viewer

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/qawatake/pitboard/internal/page"
)

// stepClock is a viewer clock the test moves by hand (no sleep).
type stepClock struct{ now time.Time }

func (c *stepClock) add(d time.Duration) { c.now = c.now.Add(d) }

func useStepClock(t *testing.T) *stepClock {
	t.Helper()
	c := &stepClock{now: time.Date(2026, 11, 30, 9, 0, 0, 0, time.Local)}
	prev := clock
	clock = func() time.Time { return c.now }
	t.Cleanup(func() { clock = prev })
	return c
}

// topApp is the jump report with the cursor moved down off the top (the
// person's own move: j), and its time settled.
func topApp(t *testing.T) (*app, *view, *stepClock) {
	t.Helper()
	c := useStepClock(t)
	st := testStore(t)
	os.WriteFile(st.ReportPath(), []byte(jumpReport()), 0o644)
	a := testApp(t, st)
	a.t.w, a.t.h = 80, 24
	pv := a.top()
	a.render()
	for range 5 {
		a.handle(key{r: 'j'})
		a.render()
	}
	c.add(time.Second)
	if pv.cur == "t1:題" {
		t.Fatal("set up: still at the top")
	}
	return a, pv, c
}

func hasTop(a *app) bool { return strings.Contains(plainLines(a.bottomLines(0)), "g 先頭") }

// The second g goes to the top only within page.TopWithin of the first
// (at it exactly too); a later one leaves goto mode doing nothing, and g
// can be tried again (受け入れの表 A2 A3 A4 A5).
func TestTopWithin(t *testing.T) {
	for _, c := range []struct {
		name  string
		after time.Duration
		top   bool
	}{
		{"within", page.TopWithin - time.Millisecond, true},
		{"exactly", page.TopWithin, true},
		{"after", page.TopWithin + time.Millisecond, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			a, pv, clk := topApp(t)
			start, top, back := pv.cur, pv.top, len(pv.back)
			a.handle(key{r: 'g'})
			clk.add(c.after)
			a.handle(key{r: 'g'})
			a.render()
			if a.jumping {
				t.Fatal("still in goto mode after the second g")
			}
			if !c.top {
				if pv.cur != start || pv.top != top || len(pv.back) != back || a.msg != "" {
					t.Fatalf("late g moved: cur %q top %d back %d msg %q", pv.cur, pv.top, len(pv.back), a.msg)
				}
				// A4: g again, then g at once: the top.
				a.handle(key{r: 'g'})
				if !a.jumping {
					t.Fatal("g after a late g did not wait")
				}
				clk.add(page.TopWithin / 2)
				a.handle(key{r: 'g'})
				a.render()
			}
			if pv.cur != "t1:題" || pv.top > 1 {
				t.Fatalf("g g: cur %q top %d", pv.cur, pv.top)
			}
			if !pv.settling() {
				t.Error("g g: the line does not wait settleDelay")
			}
		})
	}
}

// g g g: the second goes to the top, the third waits anew, its time
// counted from itself (A8).
func TestTopThirdG(t *testing.T) {
	a, pv, clk := topApp(t)
	a.handle(key{r: 'g'})
	a.handle(key{r: 'g'})
	a.render()
	if pv.cur != "t1:題" {
		t.Fatalf("g g: cur %q", pv.cur)
	}
	clk.add(page.TopWithin * 3) // long after the first
	a.handle(key{r: 'g'})
	if !a.jumping || !hasTop(a) {
		t.Fatalf("third g: jumping %v hints %q", a.jumping, plainLines(a.bottomLines(0)))
	}
	clk.add(page.TopWithin)
	if !hasTop(a) {
		t.Error("third g: g 先頭 gone before its own time ran out")
	}
	clk.add(time.Millisecond)
	if hasTop(a) {
		t.Error("third g: g 先頭 still listed after its time")
	}
}

// Letters, digits and - work whenever they come; esc, G, j and a letter
// with no place leave (A9 to A15).
func TestTopKeysAfterTime(t *testing.T) {
	for _, late := range []time.Duration{0, page.TopWithin * 4} {
		// A9 A10: a letter goes to its place.
		a, pv, clk := topApp(t)
		a.handle(key{r: 'g'})
		clk.add(late)
		a.handle(key{r: 'e'})
		a.render()
		if a.jumping || pv.cur != "fold:1" {
			t.Errorf("late %v: g e: jumping %v cur %q", late, a.jumping, pv.cur)
		}
		// A12: - goes back.
		a.handle(key{r: 'g'})
		clk.add(late)
		a.handle(key{r: '-'})
		a.render()
		if pv.cur == "fold:1" {
			t.Errorf("late %v: g - did not go back", late)
		}
		// A13 A14 A15: they leave, nothing moves.
		for _, k := range []key{{name: "esc"}, {r: 'G'}, {r: 'j'}, {r: 'z'}} {
			at := pv.cur
			a.handle(key{r: 'g'})
			clk.add(late)
			a.handle(k)
			a.render()
			if a.jumping || pv.cur != at {
				t.Errorf("late %v: g %q: jumping %v cur %q (was %q)", late, k.name+string(k.r), a.jumping, pv.cur, at)
			}
		}
	}
}

// A digit follows the cursor line's jump after the time too (A11).
func TestTopDigitAfterTime(t *testing.T) {
	clk := useStepClock(t)
	st := testStore(t)
	os.WriteFile(st.ReportPath(), []byte("<Title>題</Title>\n\n<Item id=\"a\">行 a</Item>\n<Item id=\"b\">[行 a へ](#a)</Item>\n<Item id=\"c\">行 c</Item>\n"), 0o644)
	a := testApp(t, st)
	pv := a.top()
	a.render()
	for pv.cur != "b" {
		a.handle(key{r: 'j'})
		a.render()
	}
	a.handle(key{r: 'g'})
	clk.add(page.TopWithin * 4)
	a.handle(key{r: '1'})
	a.render()
	if a.jumping || pv.cur != "a" {
		t.Errorf("late g 1: jumping %v cur %q", a.jumping, pv.cur)
	}
}

// Once the time has passed, the list no longer shows g 先頭, with no key
// pressed; the loop is told when to draw it again (A1 A18). With no place
// at all the list is esc alone then.
func TestTopHintRunsOut(t *testing.T) {
	a, _, clk := topApp(t)
	if a.topExpiry() != nil {
		t.Error("a timer while g does not wait")
	}
	a.handle(key{r: 'g'})
	if !hasTop(a) || a.topExpiry() == nil {
		t.Fatalf("g: hints %q", plainLines(a.bottomLines(0)))
	}
	clk.add(page.TopWithin)
	if !hasTop(a) {
		t.Error("g 先頭 gone at the time exactly")
	}
	clk.add(time.Millisecond)
	hints := plainLines(a.bottomLines(0))
	if strings.Contains(hints, "先頭") || !strings.Contains(hints, "esc やめる  a お知らせ") {
		t.Errorf("after the time: hints %q", hints)
	}
	if a.topExpiry() != nil {
		t.Error("a timer after the time ran out")
	}
	if !a.jumping {
		t.Error("goto mode left by the time alone")
	}
}

// A rewrite while g waits leaves goto mode (as before): a g after it waits
// anew and does not go to the top (A19).
func TestTopAfterRewrite(t *testing.T) {
	a, pv, clk := topApp(t)
	at := pv.cur
	a.handle(key{r: 'g'})
	os.WriteFile(a.st.ReportPath(), []byte(jumpReport()+"\n<Item id=\"new\">新しい</Item>\n"), 0o644)
	future := time.Now().Add(time.Hour)
	os.Chtimes(a.st.ReportPath(), future, future)
	a.tickReload()
	if a.jumping || a.msg != msgMoved {
		t.Fatalf("rewrite: jumping %v msg %q", a.jumping, a.msg)
	}
	clk.add(page.TopWithin / 2)
	a.handle(key{r: 'g'})
	a.render()
	if !a.jumping || pv.cur != at {
		t.Errorf("g after the rewrite: jumping %v cur %q", a.jumping, pv.cur)
	}
}

// Keys the terminal read together (a paste, a key repeat) share one time:
// g g read at once is the top, however late the viewer handles them (A22).
func TestTopReadTogether(t *testing.T) {
	a, pv, clk := topApp(t)
	at := clk.now
	a.handle(key{r: 'g', at: at})
	clk.add(page.TopWithin * 4) // handled late
	a.handle(key{r: 'g', at: at})
	a.render()
	if pv.cur != "t1:題" {
		t.Errorf("g g read together: cur %q", pv.cur)
	}
}

// After g g the line waits settleDelay for x and options, but not for g
// (E1) nor G (E2); the two times are apart (E4).
func TestTopAndSettle(t *testing.T) {
	if page.TopWithin == settleDelay {
		t.Fatal("page.TopWithin is settleDelay")
	}
	a, pv, _ := topApp(t)
	a.handle(key{r: 'g'})
	a.handle(key{r: 'g'})
	a.render()
	if !pv.settling() {
		t.Fatal("g g: not settling")
	}
	a.handle(key{r: 'g'})
	if !a.jumping {
		t.Error("E1: g while the line settles did not wait")
	}
	a.handle(key{name: "esc"})
	a.handle(key{r: 'G'})
	a.render()
	if keys := pv.navKeys(); pv.cur != keys[len(keys)-1] {
		t.Errorf("E2: G right after g g: cur %q", pv.cur)
	}
}

// The two times are kept apart (E4): between them (settleDelay passed,
// page.TopWithin not yet), the line moved to by G no longer waits while a
// second g still goes to the top; past page.TopWithin, a second g leaves.
func TestTopAndSettleApart(t *testing.T) {
	if !(settleDelay < page.TopWithin) {
		t.Skip("the test reads the times in this order")
	}
	between := (settleDelay + page.TopWithin) / 2
	a, pv, clk := topApp(t)
	a.handle(key{r: 'G'})
	a.render()
	a.handle(key{r: 'g'})
	clk.add(between)
	if pv.settling() {
		t.Fatalf("still settling %v after G", between)
	}
	if !hasTop(a) {
		t.Fatalf("g 先頭 gone %v after g", between)
	}
	a.handle(key{r: 'g'})
	a.render()
	if pv.cur != "t1:題" {
		t.Fatalf("g g %v apart: cur %q", between, pv.cur)
	}

	// Past page.TopWithin: the second g leaves.
	a.handle(key{r: 'G'})
	a.render()
	last := pv.cur
	a.handle(key{r: 'g'})
	clk.add(page.TopWithin + time.Millisecond)
	a.handle(key{r: 'g'})
	a.render()
	if pv.cur != last || a.jumping {
		t.Errorf("late g after G: cur %q jumping %v", pv.cur, a.jumping)
	}
}
