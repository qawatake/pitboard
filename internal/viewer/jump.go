package viewer

import (
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/qawatake/pitboard/internal/page"
	"github.com/qawatake/pitboard/internal/report"
)

// g goes to a place in the report: each notice, each Section, each
// top-level Fold and each marked line (including closed parents showing
// a child's mark) gets a letter (a to z but
// g, from the top of the report, on screen or not; past the 25th none). The letter is drawn at the head of its row (the
// cursor's column) when it is on screen, and the hints line lists them.
// The letters are given when g is pressed and stay until it is left: a
// rewrite of the report meanwhile leaves it (msgMoved), so a letter never
// comes to mean another place.

// jumpTargets is where g can go, in the order of the report (the first
// page.MaxJumps lettered).
func (a *app) jumpTargets(pv *view) []page.Jump {
	if pv == nil || a.st == nil || a.b.NoSession || pv.Missing {
		return nil
	}
	return slices.DeleteFunc(a.b.Jumps(pv.showHidden), func(j page.Jump) bool {
		if !j.ClosedOnly {
			return false
		}
		if pv.open[j.Node.Key] {
			return true
		}
		for _, f := range j.Folds {
			if !pv.open[f.Key] {
				return true
			}
		}
		return false
	})
}

// jumpLetter is the letter of the i-th place: a to z, skipping g (g in
// goto mode always leaves it).
func jumpLetter(i int) string { return page.JumpLetter(i) }

// jumpIndex is which place letter r goes to (-1: none).
func jumpIndex(r rune, n int) int { return page.JumpIndex(r, n) }

// startJump enters goto mode with the letters given now, the digits of
// the cursor line's jumps, and - when a jump can be gone back. It is
// entered whenever the page has a stop, for g g (the top) to work. at is
// when the g was pressed (keyTime).
func (a *app) startJump(pv *view, at time.Time) {
	ts := a.jumpTargets(pv)
	var links []page.Link
	more := 0
	if pv != nil && a.st != nil && !a.b.NoSession {
		for _, l := range a.b.LinksOf(pv.nodeAt(pv.cur), pv.showHidden) {
			if l.Num > 0 {
				links = append(links, l)
			} else {
				more++
			}
		}
	}
	if len(ts) > 0 || len(links) > 0 || (pv != nil && (len(pv.back) > 0 || len(pv.navKeys()) > 0)) {
		a.jumping, a.jumpTo, a.jumpLinks, a.jumpMore, a.jumpAt = true, ts, links, more, at
	}
}

// stopJump leaves goto mode.
func (a *app) stopJump() {
	a.jumping, a.jumpTo, a.jumpLinks, a.jumpMore, a.jumpAt = false, nil, nil, 0, time.Time{}
}

// keyTime is when k was pressed: when the terminal read it (keys read
// together, as a paste, share one time), or now (a key made in a test).
func keyTime(k key) time.Time {
	if k.at.IsZero() {
		return clock()
	}
	return k.at
}

// topLive says whether a g now would still be g g (the list shows g 先頭
// while it is).
func (a *app) topLive() bool {
	return a.jumping && clock().Sub(a.jumpAt) <= page.TopWithin
}

// topExpiry is a channel that fires when g g runs out, for the loop to
// draw the list again without g 先頭 (nil: nothing to wait for).
func (a *app) topExpiry() <-chan time.Time {
	if !a.topLive() {
		return nil
	}
	return time.After(page.TopWithin - clock().Sub(a.jumpAt) + time.Millisecond)
}

// remember pushes where pv is now, for - to come back to.
func (pv *view) remember() {
	pv.back = append(pv.back, backPos{cur: pv.cur, top: pv.top})
	if len(pv.back) > maxBack {
		pv.back = pv.back[len(pv.back)-maxBack:]
	}
}

// followLink goes to the row l points at: the Folds around it open, the
// cursor on it, scrolled into view. The viewer moved the cursor, so the
// line waits settleDelay before options and x.
func (a *app) followLink(pv *view, l page.Link) {
	if l.URL != "" {
		// An outside link: handed to the OS. Nothing moves, and it is not
		// a jump to come back from.
		if err := a.openURL(l.URL); err != nil {
			a.msg = page.MsgOpenFailed + err.Error()
		}
		return
	}
	f, ok := a.b.Follow(l.Target)
	switch {
	case !ok:
		a.msg = msgMoved
		return
	case f.Hidden && !pv.showHidden:
		a.msg = page.MsgLinkHidden
		return
	}
	pv.remember()
	for _, k := range f.Open {
		pv.open[k] = true
	}
	pv.cur, pv.lock, pv.placed = f.Key, false, false
	pv.auto, pv.autoAt = f.Key, time.Time{}
	pv.follow = true
}

// goBack returns to where the last jump came from (only the cursor and
// the scroll: nothing is opened or closed).
func (a *app) goBack(pv *view) {
	if len(pv.back) == 0 {
		return
	}
	p := pv.back[len(pv.back)-1]
	pv.back = pv.back[:len(pv.back)-1]
	if pv.nodeAt(p.cur) == nil {
		return
	}
	pv.cur, pv.top, pv.lock, pv.placed = p.cur, p.top, false, false
	pv.auto, pv.autoAt = p.cur, time.Time{}
}

// markJumps puts the letters at the head of the rows they go to: a
// place's heading, a marked line's first row (the cursor's column: the >
// gives way).
func (a *app) markJumps(rows []row, ts []page.Jump) {
	ts = ts[:min(len(ts), page.MaxJumps)]
	seen := map[string]bool{}
	for i := range rows {
		k := rows[i].key
		if rows[i].line == "" {
			continue
		}
		first := k != "" && !seen[k]
		if first {
			seen[k] = true
		}
		for j, t := range ts {
			if (!t.Line && t.Node == rows[i].jump) || (t.Line && first && t.Node.Key == k) {
				line := rows[i].line
				// Replace only a drawn gutter cell. Keeping the leading
				// escapes after the letter preserves the body's styling.
				forVisible(line, func(pos int, r rune) bool {
					if r == ' ' || r == '>' {
						line = line[:pos] + line[pos+1:]
					}
					return false
				})
				rows[i].line = plainText(jumpLetter(j), cStructure+bold).String() + line
				break
			}
		}
	}
}

// jumpTitle is what the hints call a place (a marked line: its title).
func jumpTitle(n *report.Node) string { return report.PlainOf(n.Text) }

// minJumpTitle is how short the titles in the list of places may be cut
// before places are left out of it.
const minJumpTitle = 6

// jumpLines replaces the hints while g waits: "esc やめる" first, then
// every place with its letter, wrapped on at most a third of the screen
// (three lines at most, one at least). When they do not fit, the titles are
// cut evenly (none shorter than minJumpTitle), then the places at the end
// are left out for "… +N" (their letters still work).
func (a *app) jumpLines(ts []page.Jump) []string {
	room := a.room(0, nil)
	most := max(min(3, a.t.h/3), 1)
	// Past page.MaxJumps, no letter: counted in "… +N" with those left
	// out of the list.
	lettered := min(len(ts), page.MaxJumps)
	titles := make([]text, lettered)
	long := 0
	for i := range lettered {
		titles[i] = plainText(jumpTitle(ts[i].Node), "").capped(titleCap)
		long = max(long, titles[i].width())
	}
	// lay wraps the first k places, titles cut to cut cells (0: whole).
	// The cursor line's links (digits) and - back come after the places,
	// and are never left out.
	var tail []hint
	for _, l := range a.jumpLinks {
		d := a.b.LinkWord(l, minJumpTitle*2)
		if l.InText {
			// A link out in the text: its URL, as nothing else shows it
			// while g waits (or at all, with more than one), without
			// http(s):// as the browser's list (SPEC.md: リンク).
			w := minJumpTitle * 4
			d = midCut(shortURL(l.URL, 0), w)
		}
		if l.URL != "" {
			d = page.ArrowOut + " " + d // outside: told from a row
		}
		tail = append(tail, hint{k: strconv.Itoa(l.Num), d: d})
	}
	if a.jumpMore > 0 {
		// Past the ninth, no digit: how many, after the digits.
		tail = append(tail, hint{k: "…", d: fmt.Sprintf("+%d", a.jumpMore)})
	}
	if pv := a.top(); pv != nil && len(pv.back) > 0 {
		tail = append(tail, hint{k: "-", d: page.WordBack})
	}
	// g g (the top) comes last, and is the first left out when the list
	// does not fit whole (it still works). Once page.TopWithin has passed
	// it no longer does, and is not listed.
	top := hint{k: "g", d: page.WordTop}
	withTop := a.topLive()
	lay := func(k, cut int, withTop bool) [][]hint {
		hs := []hint{{k: "esc", d: "やめる"}}
		for i := range k {
			t := titles[i]
			if cut > 0 && t.width() > cut {
				t = t.trunc(cut)
			}
			hs = append(hs, hint{k: jumpLetter(i), d: t.plain()})
		}
		if k < len(ts) {
			hs = append(hs, hint{k: "…", d: fmt.Sprintf("+%d", len(ts)-k)})
		}
		hs = append(hs, tail...)
		if withTop {
			hs = append(hs, top)
		}
		var out [][]hint
		var line []hint
		for _, h := range hs {
			if len(line) > 0 && keyHints(append(line, h)).width() > room {
				out, line = append(out, line), nil
			}
			line = append(line, h)
		}
		return append(out, line)
	}
	draw := func(ls [][]hint) []string {
		out := make([]string, len(ls))
		for i, l := range ls {
			out[i] = a.compose(false, 0, nil, keyHints(l), nil)
		}
		return out
	}
	if ls := lay(lettered, 0, withTop); len(ls) <= most {
		return draw(ls)
	}
	if ls := lay(lettered, 0, false); len(ls) <= most {
		return draw(ls)
	}
	for cut := long - 1; cut >= minJumpTitle; cut-- {
		if ls := lay(lettered, cut, false); len(ls) <= most {
			return draw(ls)
		}
	}
	for k := lettered - 1; k > 0; k-- {
		if ls := lay(k, minJumpTitle, false); len(ls) <= most {
			return draw(ls)
		}
	}
	// Too narrow for even one place: esc and how many there are.
	ls := lay(0, minJumpTitle, false)
	return draw(ls[:min(most, len(ls))])
}

// handleJump takes the key after g: a letter goes to its place, a digit
// follows that link of the cursor's line, - goes back where the last jump
// came from, g goes to the top of the report; anything else (esc, a key
// nothing has) leaves without doing anything.
func (a *app) handleJump(k key) {
	ts, links, at, t := a.jumpTo, a.jumpLinks, a.jumpAt, keyTime(k)
	a.stopJump()
	if k.name != "" {
		return
	}
	if a.onComments() {
		switch k.r {
		case 'g':
			if t.Sub(at) <= page.TopWithin {
				a.listEdge(-1)
			}
		case 'o':
			if c := a.listCur(); c != nil && a.lcurShown {
				a.goToComment(c)
			}
		default:
			if c := a.listCur(); c != nil && a.lcurShown && k.r >= '1' && k.r <= '9' {
				if as := a.b.Answers(c); int(k.r-'1') < len(as) {
					// A row hidden or moved stays refused, on this screen.
					a.msg = ""
					a.followLink(a.top(), page.Link{Target: as[k.r-'1'].ID})
					if a.msg == "" {
						a.view = viewReport
					}
				}
			}
		}
		return
	}
	pv := a.top()
	if k.r == '-' {
		a.goBack(pv)
		return
	}
	if k.r == 'g' {
		// g g: only when the second came soon after the first. Later, it
		// leaves (as a key nothing has), and g can be pressed anew.
		if t.Sub(at) <= page.TopWithin {
			a.toEdge(pv, -1)
		}
		return
	}
	if i := page.LinkIndex(k.r, links); i >= 0 {
		a.followLink(pv, links[i])
		return
	}
	if i := jumpIndex(k.r, min(len(ts), page.MaxJumps)); i >= 0 {
		if ts[i].Line {
			a.goToLine(pv, ts[i])
			return
		}
		pv.remember()
		a.goTo(pv, ts[i].Node)
	}
}

// goToLine is g to a marked line, as space goes there: what is around it
// opened, the cursor on it, brought into view. It goes there even when the
// mark has gone since g (the letters stay what they were).
func (a *app) goToLine(pv *view, j page.Jump) {
	was := map[string]bool{}
	for _, f := range j.Folds {
		was[f.Key] = pv.open[f.Key]
		pv.open[f.Key] = true
	}
	if pv.nodeAt(j.Node.Key) == nil {
		// Not a stop now (hidden meanwhile): nothing moves.
		for k, o := range was {
			pv.open[k] = o
		}
		a.msg = msgMoved
		return
	}
	pv.remember()
	pv.cur, pv.follow, pv.lock, pv.placed = j.Node.Key, true, false, false
	pv.auto, pv.autoAt = j.Node.Key, time.Time{}
}

// goTo puts the cursor on the first stop of n (a notice or Fold: n
// itself) and scrolls its heading to the top of the page. A Section with
// no stop only scrolls. The viewer moved the cursor, so the line waits
// settleDelay before reactions.
func (a *app) goTo(pv *view, n *report.Node) {
	key := ""
	switch n.Kind {
	case report.KindNotice, report.KindDetails:
		key = n.Key
	default:
		in := map[string]bool{}
		// The first row it holds (a line of text is only read).
		report.WalkAll(n.Kids, func(c *report.Node) { in[c.Key] = report.Row(c) })
		for _, k := range pv.navKeys() {
			if in[k] {
				key = k
				break
			}
		}
	}
	if key != "" {
		pv.cur, pv.lock, pv.placed = key, false, false
		pv.auto, pv.autoAt = key, time.Time{}
	}
	pv.follow = n.Kind == report.KindNotice
	if n.Kind == report.KindNotice {
		return
	}
	for i, r := range a.rows(pv) {
		if r.jump == n {
			pv.top = i
			break
		}
	}
}

// toEdge is g g (d -1) and G (d 1): the cursor to the report's first stop
// (its title) or its last, the page scrolled to that end; when the last
// line is taller than the screen, its head is on screen. The notices are
// not among them (pinned above the page). Where it was is remembered for
// g -, and the line waits settleDelay before reactions, as after g.
// Already there, at that end, nothing happens.
func (a *app) toEdge(pv *view, d int) {
	if pv == nil {
		return
	}
	notice := map[string]bool{}
	report.WalkDeep(pv.notices(), func(n *report.Node) { notice[n.Key] = true })
	rows := a.rows(pv)
	key, at := "", -1
	for i, r := range rows {
		if r.key == "" || notice[r.key] || pv.nodeAt(r.key) == nil {
			continue
		}
		if key == "" || d > 0 {
			key, at = r.key, i
		}
		if d < 0 {
			break
		}
	}
	if key == "" {
		return
	}
	top := 0
	if d > 0 {
		top = min(max(len(rows)-max(pv.viewH, 1), 0), at)
	}
	at0 := pv.top == top
	if d < 0 && pv.top == 1 && len(a.sendMark()) > 0 {
		at0 = true // the line of what is not sent takes the blank first row
	}
	if pv.cur == key && at0 {
		return
	}
	pv.remember()
	pv.cur, pv.top, pv.lock, pv.placed, pv.follow = key, top, false, false, false
	pv.auto, pv.autoAt = key, time.Time{}
}

// ---- reading what is taller than the screen ----

// stopRows is where each stop's first row is among the rows of the page.
func (a *app) stopRows(pv *view) map[string]int {
	out := map[string]int{}
	for i, r := range a.rows(pv) {
		if _, ok := out[r.key]; r.key != "" && !ok {
			out[r.key] = i
		}
	}
	return out
}

// scrollToward moves the page half a screen toward the next stop (d = 1)
// or the one before (d = -1) when that stop is off the screen with rows
// between it and the screen not seen yet, at most until the stop comes on
// screen. The cursor does not move (it may go off the screen). It reports
// whether it scrolled.
func (a *app) scrollToward(pv *view, d int) bool {
	h := max(pv.viewH, 1)
	half := max(h/2, 1)
	pos := a.stopRows(pv)
	keys := pv.navKeys()
	i := index(keys, pv.cur)
	if d > 0 {
		if i < 0 || i+1 >= len(keys) {
			return false
		}
		next, ok := pos[keys[i+1]]
		if !ok || next <= pv.top+h {
			return false
		}
		pv.top = min(pv.top+half, next-h+1)
		return true
	}
	if i <= 0 {
		return false
	}
	prev, ok := pos[keys[i-1]]
	if !ok || prev+1 >= pv.top {
		return false
	}
	pv.top = max(pv.top-half, prev)
	return true
}

// reactKey says whether k reacts to the cursor's line (y n x r c, an
// option's key, esc on an answered Ask): while that line is off the
// screen, it only brings it back.
func (a *app) reactKey(pv *view, k key) bool {
	return (k.r != 0 || k.name == "esc") && a.b.Acts(pv.nodeAt(pv.cur), keyOf(k))
}
