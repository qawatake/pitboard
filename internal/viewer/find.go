package viewer

import (
	"strings"

	"github.com/qawatake/pitboard/internal/page"
)

// ---- / on the comments screen: searching the comments ----

// finder is the search field, while it is open: one line where the hints
// were. What it holds narrows the list as it is typed (app.find).
type finder struct {
	ed edit
	// before is the comment the cursor was on when / was pressed: esc
	// goes back to it.
	before int
}

// foundWordMax is how many cells of the words the hints show while the
// list is narrowed (cut with … past it).
const foundWordMax = 16

// startFind opens the search field with the words the list is narrowed to
// now, if any.
func (a *app) startFind() {
	a.finding = &finder{ed: newEdit(a.find), before: a.lcur}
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
		if !page.Searching(a.find) {
			a.find = ""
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
	case "ctrl+n", "down":
		a.listMove(1)
		return
	case "ctrl+p", "up":
		a.listMove(-1)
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
	a.find = e.String()
	a.lfollow = true
}

// unfind gives up the search: every comment again, the cursor back on the
// comment it was on before /.
func (a *app) unfind(f *finder) {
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
	room := a.room(0, nil)
	// A long query keeps the input position in view: its head goes first.
	for len(before) > 0 && body.width()+before.width()+1 > room {
		before = before[1:]
	}
	line := append(append(append(text{}, body...), before...), after...)
	a.inAt = [2]int{0, lgutter + markW + body.width() + before.width()}
	return []string{a.compose(false, 0, nil, line, nil)}
}

// foundHints is what heads the hints while the list is narrowed: the
// words (in the color of what the person entered) and esc 解除, kept to
// the end.
func (a *app) foundHints() []hint {
	var out []hint
	for _, h := range page.FoundHints(a.find) {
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
		}
	}
	return out
}
