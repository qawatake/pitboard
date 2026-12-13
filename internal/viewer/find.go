package viewer

import (
	"strings"
	"time"

	"github.com/qawatake/pitboard/internal/page"
	"github.com/qawatake/pitboard/internal/report"
)

// ---- / on the report and comments screens ----

// finder is the search field, while it is open: one line where the hints
// were. On the report it previews a jump, on comments it narrows the list.
type finder struct {
	ed edit
	// before is the comment the cursor was on when / was pressed: esc
	// goes back to it.
	before         int
	origin         backPos  // on the report
	opened         []string // opened for the current preview only
	miss           bool
	placed, locked bool // cursor guards before the preview
}

// foundWordMax is how many cells of the words the hints show while the
// list is narrowed (cut with … past it).
const foundWordMax = 16

// startFind reopens the current screen's query.
func (a *app) startFind() {
	if a.onComments() {
		a.finding = &finder{ed: newEdit(a.find), before: a.lcur}
	} else {
		pv := a.top()
		a.finding = &finder{ed: newEdit(a.reportFind), origin: backPos{pv.cur, pv.top},
			placed: pv.placed, locked: pv.lock}
	}
	a.finding.ed.End()
}

// handleFind is a key in the search field: letters are typed as they are
// (never made half-width), enter keeps the list narrowed and closes the
// field, esc (or backspace on an empty field) gives it up: every comment
// again, the cursor back where it was. ctrl+n ctrl+p move the cursor among
// the comments found.
func (a *app) handleFind(k key) {
	f := a.finding
	e := &f.ed
	switch k.name {
	case "enter":
		a.finding = nil
		q := &a.reportFind
		if a.onComments() {
			q = &a.find
		}
		if !page.Searching(*q) {
			*q = ""
		}
		return
	case "esc":
		a.unfind(f)
		return
	case "backspace", "ctrl+h":
		if len(e.text) == 0 {
			a.unfind(f)
			return
		}
		e.Backspace()
	case "ctrl+n", "down", "ctrl+p", "up":
		d := 1
		if k.name == "ctrl+p" || k.name == "up" {
			d = -1
		}
		if a.onComments() {
			a.listMove(d)
		} else {
			a.findReport(d)
		}
		return
	case "left", "ctrl+b":
		e.Left()
	case "right", "ctrl+f":
		e.Right()
	case "home", "ctrl+a":
		e.Home()
	case "end", "ctrl+e":
		e.End()
	case "alt+left", "alt+b":
		e.WordLeft()
	case "alt+right", "alt+f":
		e.WordRight()
	case "delete", "ctrl+d":
		e.Delete()
	case "ctrl+w", "alt+backspace":
		e.KillWordLeft()
	case "ctrl+u":
		e.KillToStart()
	case "ctrl+k":
		e.KillToEnd()
	case "":
		if k.r != 0 && k.r != '\n' {
			e.Insert(k.r)
		}
	case "text":
		e.Insert([]rune(strings.ReplaceAll(k.s, "\n", ""))...)
	default:
		return
	}
	if !a.onComments() {
		if q := e.String(); a.reportFind != q {
			a.reportFind = q
			a.findReport(0)
		}
		return
	}
	a.find = e.String()
	a.lfollow = true
}

// unfind gives up the search and restores the cursor from before /.
func (a *app) unfind(f *finder) {
	if !a.onComments() {
		a.restoreFind(f)
		a.finding, a.reportFind = nil, ""
		return
	}
	a.finding, a.find = nil, ""
	a.lcur, a.lfollow = f.before, true
}

// findLines is the bottom line while the field is open: / and what is
// typed; the terminal's own cursor goes where the next letter goes (an
// input method shows what it composes there).
func (a *app) findLines() []string {
	e := &a.finding.ed
	body := plainText("/ ", bold)
	before := plainText(string(e.text[:e.pos]), "")
	after := plainText(string(e.text[e.pos:]), "")
	var right text
	if a.finding.miss {
		right = plainText("一致なし", dim)
	}
	room := a.room(0, right)
	// A long query keeps the input position in view: its head goes first.
	for len(before) > 0 && body.width()+before.width()+1 > room {
		before = before[1:]
	}
	line := append(append(append(text{}, body...), before...), after...)
	a.inAt = [2]int{0, lgutter + markW + body.width() + before.width()}
	return []string{a.compose(false, 0, nil, line, right)}
}

// foundHints is what heads the hints while the list is narrowed: the
// words (in the color of what the person entered) and esc 解除, kept to
// the end.
func foundHints(q string) []hint {
	var out []hint
	for _, h := range page.FoundHints(q) {
		x := hint{k: h.Key, d: h.Word, keep: true}
		if h.Do == "found" {
			x.d, x.dst = plainText(h.Word, "").trunc(foundWordMax).plain(), cYours
		}
		out = append(out, x)
	}
	return out
}

// highlight is t with the words of the search (a.find) bold and
// underlined where they are; from, the cells before that are not
// searched (a head word).
func (a *app) highlight(t text, from int) text {
	if !page.Searching(a.find) {
		return t
	}
	return marked(t, from, page.Hits(t[min(from, len(t)):].plain(), a.find))
}

// marked is t with the runes in hits (counted from from) bold and
// underlined.
func marked(t text, from int, hits [][2]int) text {
	if len(hits) == 0 {
		return t
	}
	out := append(text{}, t...)
	for _, h := range hits {
		for i := h[0] + from; i < h[1]+from && i < len(out); i++ {
			out[i].st += bold + ul
			out[i].hit = true
		}
	}
	return out
}

// restoreFind undoes only the openings made for the last preview.
func (a *app) restoreFind(f *finder) {
	pv := a.top()
	for _, k := range f.opened {
		delete(pv.open, k)
	}
	f.opened, f.miss = nil, false
	if pv.cur == f.origin.cur || pv.nodeAt(f.origin.cur) != nil {
		pv.placed, pv.lock = f.placed, f.locked || pv.lock
		if pv.cur != f.origin.cur {
			pv.cur, pv.auto, pv.autoAt = f.origin.cur, f.origin.cur, time.Time{}
		}
	}
	pv.top, pv.follow = f.origin.top, false
}

// findReport searches in cursor order, wrapping once. Edits (d == 0)
// start at the original stop, so a shorter prefix cannot skip a match.
func (a *app) findReport(d int) {
	pv, f := a.top(), a.finding
	from := pv.cur
	if f != nil {
		a.restoreFind(f)
		if d == 0 {
			from = pv.cur
		}
	}
	a.findReportFrom(from, d)
}

func (a *app) findReportFrom(from string, d int) {
	if !page.Searching(a.reportFind) {
		return
	}
	pv, f := a.top(), a.finding

	// Walk a fully expanded copy, keeping the usual hidden-line rules.
	all := *pv
	all.open = map[string]bool{}
	report.WalkDeep(pv.Nodes, func(n *report.Node) { all.open[n.Key] = true })
	var lines []*report.Node
	start := 0
	all.stops(func(n *report.Node) {
		if n.Key == from {
			start = len(lines) + d
		}
		lines = append(lines, n)
	})
	if d == 0 {
		d = 1
	}
	for i := range lines {
		n := lines[(start+i*d+len(lines))%len(lines)]
		if !page.MatchesLine(n, a.reportFind) {
			continue
		}
		for p := n.Up; p != nil; p = p.Up {
			if !pv.open[p.Key] && a.canOpen(pv, p) {
				pv.open[p.Key] = true
				if f != nil {
					f.opened = append(f.opened, p.Key)
				}
			}
		}
		pv.cur, pv.follow, pv.lock, pv.placed = n.Key, true, false, false
		pv.auto, pv.autoAt = n.Key, time.Time{}
		return
	}
	if f != nil {
		f.miss = true
	} else {
		a.msg = "一致なし"
	}
}
