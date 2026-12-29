package viewer

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/qawatake/pitboard/internal/board"
	"github.com/qawatake/pitboard/internal/page"
	"github.com/qawatake/pitboard/internal/report"
)

// toneColor is the color of a Tone: yellow needs the person, green moves,
// faint waits or is done.
func toneColor(t page.Tone) string { return palette[page.ToneColor(t)] }

// wordText is a Word drawn in its color.
func wordText(w page.Word) text {
	if w.Text == "" {
		return nil
	}
	return plainText(w.Text, toneColor(w.Tone))
}

// right is what goes on the right end of a line (page.Right): the state of
// the person's latest input on it (an answer, or a comment), then the
// status the AI wrote.
func (a *app) right(pv *view, n *report.Node) text {
	r := a.b.RightOf(n)
	st := wordText(r.Status)
	if !r.At.IsZero() {
		st = plainText(page.AtWord(r.At, clock()), dim) // when the AI put it up
	}
	var re text
	switch r.Reaction {
	case "":
	default:
		re = plainText(r.Reaction, bold+cYours)
	}
	word := wordText(r.Input)
	if r.Count > 0 {
		word = append(plainText(fmt.Sprintf("%d ", r.Count), dim), word...)
	}
	mine := func(re text) text {
		switch {
		case len(re) == 0:
			return word
		case len(word) == 0:
			return re
		}
		return append(append(append(text{}, re...), plainText(" ", "")...), word...)
	}
	if n.Kind == report.KindQuestion && len(re) > 0 && r.Option != "" && !pv.open[n.Key] {
		// A closed question shows the head of the chosen option too, if
		// the line has room for it.
		head := append(append(text{}, re...), plainText(" ", "")...)
		head = append(head, plainText(r.Option, dim).trunc(answerHead)...)
		ind := indentOf(n)
		if long := join(mine(head), st); a.inlineOf(n, n.Text, "").width() <= a.room(ind, long) {
			return long
		}
	}
	return join(mine(re), st)
}

// indentOf is how far n's mark is indented: what a Fold holds goes 4 past
// the Fold's mark (2 past the first character of its title), each Fold
// within a Fold as much again; an Ask's options go 2 past its mark.
func indentOf(n *report.Node) int {
	if n.Kind == report.KindChoice {
		return max(n.Depth-1, 0)*4 + 2
	}
	return n.Depth * 4
}

// answerHead is how much of the chosen option a closed question shows.
const answerHead = page.AnswerHead

// markOf is the mark at the head of a line. Done items always show ✓;
// otherwise opening wins over the kind.
func markOf(k report.Kind, canOpen, open bool) text {
	switch {
	case k == report.KindDoor:
		return plainText("→", cStructure)
	case k == report.KindDone:
		return plainText("✓", dim)
	case k == report.KindQuestion:
		return plainText("?", cNeed) // even when a long question opens
	case canOpen && open:
		return plainText(page.SignOpen, bold)
	case canOpen:
		return plainText(page.SignClosed, "")
	case k == report.KindDoing, k == report.KindTodo:
		// Nothing to open: a quiet dot. How far it is goes at the right end.
		return plainText("·", dim)
	case k == report.KindPlain:
		return plainText("·", dim)
	}
	return nil
}

func (a *app) rows(pv *view) []row {
	var rows []row
	blank := func() {
		if len(rows) > 0 && rows[len(rows)-1].line != "" {
			rows = append(rows, row{})
		}
	}
	rows = append(rows, row{}) // top padding
	switch {
	case a.st == nil && !isDir(filepath.Join(a.base, ".pitboard")):
		return append(rows, a.para(0, plainText(msgNoBoard, dim))...)
	case a.st == nil:
		return append(rows, a.para(0, plainText(msgNoSession, dim))...)
	case a.b.NoSession:
		return append(rows, a.para(0, plainText(page.MsgNoSuchSession(a.st.Session), dim))...)
	case pv.Missing && a.b.AwaitingRequest():
		return append(rows, a.para(0, plainText("m で最初の依頼を書く → Enter で確定 → s で送信", ""))...)
	case pv.Missing:
		return append(rows, a.para(0, plainText(msgNoReport, dim))...)
	case pv.Err != "":
		rows = append(rows, a.para(0, plainText("読めませんでした: "+pv.Err, cBad))...)
		blank()
	}
	if pv.Err == "" && pv.ReadErr == "" && len(pv.Nodes) == 0 && len(pv.Probs) == 0 {
		return append(rows, a.para(0, plainText(msgEmpty, dim))...)
	}
	if pv.ReadErr != "" {
		rows = append(rows, a.para(0, plainText(pv.ReadErr, cBad+bold))...)
		blank()
	}
	if pv.Fixing {
		rows = append(rows, a.para(0, plainText(page.MsgFixing, dim))...)
		blank()
	}
	if len(pv.Probs) > 0 {
		head := page.MsgProblems
		if report.Partial(pv.Probs) {
			head += page.MsgPartial
		}
		rows = append(rows, a.para(0, plainText(head, cBad+bold))...)
		for _, pr := range pv.Probs {
			rows = append(rows, a.para(0, plainText(page.ProblemLine(pr), cBad))...)
		}
		blank()
	}
	// A Fold at the top level is a division of the page as a Section is:
	// its title is drawn as a Section's heading.
	outer := map[*report.Node]bool{}
	for _, n := range pv.Nodes {
		if n.Kind == report.KindDetails {
			outer[n] = true
		}
	}
	chosen := "" // the answered Option of the Ask being drawn
	var curAsk *report.Node
	pv.ends = map[string]int{}
	pv.lines = map[string]bool{}
	for _, k := range pv.navKeys() {
		pv.lines[k] = true
	}
	defer func() { cursorRow(rows, pv.cur) }()
	defer a.rowNums(pv)()
	pv.walk(func(n *report.Node) {
		sel := n.Key != "" && n.Key == pv.cur
		ind := indentOf(n)
		open := pv.open[n.Key]
		switch n.Kind {
		case report.KindNotice:
			// Pinned above the page (pinned), unless opened too tall to
			// pin: then the head of the page.
			if a.unpinned[n.Key] {
				rows = append(rows, a.noticeHead(pv, n, 0)...)
				c := a.noticeBody(pv, n)
				rows = append(rows, c...)
				pv.ends[n.Key] = len(rows)
				blank()
			}
		case report.KindTitle:
			rows = append(rows, a.textRows(pv, n, 0, a.inlineOf(n, n.Text, bold))...)
			rows = append(rows, row{})
		case report.KindSection:
			blank()
			h := a.textRows(pv, n, 0, a.inlineOf(n, n.Text, bold+cStructure))
			h[0].jump = n
			rows = append(rows, h...)
			if page.EmptySection(n) {
				rows = append(rows, a.para(0, plainText(page.MsgNone, dim))...)
			}
		case report.KindPara:
			blank()
			rows = append(rows, a.textRows(pv, n, ind, a.paraText(n, ""))...)
			rows = append(rows, row{})
		case report.KindCode:
			blank()
			rows = append(rows, a.codeRows(pv, n, ind+2, "")...)
			rows = append(rows, row{})
		case report.KindChoice:
			defer func() {
				// After the last option of an open Ask, a blank line.
				if curAsk != nil && len(curAsk.Kids) > 0 && curAsk.Kids[len(curAsk.Kids)-1] == n {
					blank()
				}
			}()
			label := plainText(n.Label+"  ", dim)
			var mark text
			if chosen != "" && n.Label == chosen {
				mark = plainText("●", bold+cYours)
			}
			lns := a.inlineOf(n, n.Text, "").wrap(a.room(ind, nil) - label.width())
			rows = append(rows, row{line: a.compose(false, ind, mark, append(label, lns[0]...), nil)})
			for _, ln := range lns[1:] {
				rows = append(rows, row{line: a.compose(false, ind+label.width(), nil, ln, nil)})
			}
		default: // todo, done, doing, question, plain, link, details
			if (n.Kind == report.KindDetails && n.Depth == 0) || (n.Kind == report.KindPlain && n.Gap) {
				blank()
			}
			if n.Kind == report.KindQuestion {
				chosen, curAsk = "", n
				if e, ok := a.b.State.React[n.ID]; ok && n.ID != "" && e.Line == n.Sig() {
					chosen = e.Value
				}
			}
			base := ""
			switch n.Kind {
			case report.KindDone:
				base = dim
			case report.KindDoor:
				base = cStructure
			}
			hidden := pv.isHidden(n) // drawn only while H shows hidden lines
			heading := outer[n] && !hidden
			switch {
			case hidden:
				base = dim
			case heading:
				base = bold + cStructure
			}
			body, right := a.inlineOf(n, n.Text, base).capped(titleCap), a.right(pv, n)
			if n.Kind == report.KindDoor {
				body = a.linkTitle(pv, n, body)
			}
			nav := pv.navigable(n)
			// Titles wrap; nothing is cut, so a line opens only for what it
			// holds.
			can := nav && a.canOpen(pv, n)
			if can && open {
				// Open: the title in bold, so it stands apart from what it
				// holds (in the normal weight).
				body = a.inlineOf(n, n.Text, base+bold).capped(titleCap)
			}
			// A line the cursor cannot stop at cannot be opened either, so
			// what it holds is always shown.
			shown := (can && open) || (!nav && n.Kind != report.KindDetails)
			mark := markOf(n.Kind, can, open)
			switch {
			case hidden:
				mark = plainText("⌀", dim)
			case heading:
				mark = plainText(mark.plain(), bold+cStructure) // open or not, as the heading
			}
			var lns []row
			if n.Kind == report.KindPlain {
				if !hidden {
					mark = nil // the list's own mark
				}
				lns = a.listItem(pv, ind, n, base, mark, right)
			} else {
				lns = a.line(sel, ind, mark, body, right)
			}
			if nav {
				lns[0].key = n.Key
				lns[0].line = a.lineMark(lns[0].line, n)
			}
			if n.Kind == report.KindDetails {
				lns[0].jump = n
			}
			rows = append(rows, lns...)
			if shown {
				// What it holds, 2 past the title's text (4 past its mark),
				// and a blank line after it when opened.
				var c []row
				if n.Kind == report.KindDetails {
					// An open Fold: the thoughts on it right under its
					// title, among what it holds (marks in their column).
					c = a.thoughtRows(pv, n, ind+4)
				} else {
					c = a.contents(pv, n, ind+2)
				}
				rows = append(rows, c...)
				if nav {
					pv.ends[n.Key] = len(rows)
				}
				if can && open && len(c) > 0 && n.Kind != report.KindDetails {
					blank()
				}
			} else if nav {
				pv.ends[n.Key] = len(rows)
			}
		}
	})
	return rows
}

// rowNums makes the links of the lines of the cursor's row carry their
// digits while they are drawn (page.LinkNums: by line, so no other line
// gets one), when g waits: the cursor on the row's own line or on a line
// of its text (page.LinkRow). What it returns puts it back.
func (a *app) rowNums(pv *view) func() {
	if !a.jumping || len(a.jumpLinks) == 0 {
		return func() {}
	}
	prev := a.linkNums
	a.linkNums = a.b.LinkNums(pv.nodeAt(pv.cur), pv.showHidden)
	return func() { a.linkNums = prev }
}

// paraText is a paragraph as drawn: a small heading is bold in the color of
// section headings.
func (a *app) paraText(n *report.Node, base string) text {
	if n.Head {
		return a.inlineOf(n, n.InlineText(), base+bold+cStructure)
	}
	return a.inlineOf(n, n.Text, base)
}

// listMark is the mark of a list line: its number, or · - · by level.
func listMark(n *report.Node) text {
	switch {
	case n.Num != "":
		return plainText(n.Num+" ", "")
	case n.Level == 1:
		return plainText("-", dim)
	}
	return plainText("·", dim)
}

// textRows is a line of text (the title, a heading, a paragraph) as drawn
// at indent ind: wrapped, with what the person wrote on it at its right
// end, and a stop of its own (lineRows).
func (a *app) textRows(pv *view, n *report.Node, ind int, t text) []row {
	if right := a.right(pv, n); len(right) > 0 {
		return a.lineRows(pv, n, a.titled(false, ind, 0, nil, t, right, 0))
	}
	return a.lineRows(pv, n, a.para(ind, t))
}

// lineRows makes rs, the rows of line n, a stop when the cursor stops at
// n: its key on the first row, the rest the same line wrapped (so the
// screen brings all of it into view).
func (a *app) lineRows(pv *view, n *report.Node, rs []row) []row {
	if len(rs) == 0 || !pv.lines[n.Key] {
		return rs
	}
	rs[0].key = n.Key
	rs[0].line = a.lineMark(rs[0].line, n)
	for i := range rs[1:] {
		rs[i+1].cont = true
	}
	return rs
}

// cursorRow puts the cursor on the first row of line key when no row has
// it yet (a line of text: a row draws its own).
func cursorRow(rows []row, key string) {
	if key == "" {
		return
	}
	for _, r := range rows {
		if r.isCur {
			return
		}
	}
	for i, r := range rows {
		if r.key == key && strings.HasPrefix(r.line, " ") {
			rows[i].isCur, rows[i].line = true, ">"+r.line[1:]
			return
		}
	}
}

// listItem draws a list line and the lines nested under it. Its text
// wraps to where it starts (past a number wider than the mark field), and
// each level is indented 2 more. mark replaces the list's own mark if set.
func (a *app) listItem(pv *view, ind int, n *report.Node, base string, mark, right text) []row {
	rows, _ := a.listItemOwn(pv, ind, n, base, mark, right)
	return rows
}

// listItemOwn is listItem, and how many rows its own text takes (its
// sub-items left out): what makes its list loose (page.Loose).
func (a *app) listItemOwn(pv *view, ind int, n *report.Node, base string, mark, right text) ([]row, int) {
	if len(mark) == 0 {
		mark = listMark(n)
	}
	extra := max(mark.width()-markW, 0)
	// Neither the cursor (it only puts its > in the gutter: cursorRow) nor
	// what is at the right end changes how a line is laid out.
	out := a.measured(ind, extra, mark, n, base, right)
	own := len(out)
	if n.Inner {
		out = a.lineRows(pv, n, out) // a row's own key is set by rows
	}
	return append(out, a.listLines(pv, ind+markW+extra, n.Subs, base)...), own
}

// listLines draws the lines of one list (one level under one parent): with
// a blank row between all of them when any takes more than one row
// (page.Loose). A nested list decides for itself.
func (a *app) listLines(pv *view, ind int, ls []*report.Node, base string) []row {
	var parts [][]row
	var lines []int
	for _, s := range ls {
		var mark text
		b := base
		if pv.isHidden(s) {
			// A line of an Item's contents the person hid, shown with H:
			// faint, ⌀ for its own mark (as a hidden "- " row).
			mark, b = plainText("⌀", dim), dim
		}
		r, own := a.listItemOwn(pv, ind, s, b, mark, a.right(pv, s))
		parts, lines = append(parts, r), append(lines, own)
	}
	loose := page.Loose(lines)
	var out []row
	for i, p := range parts {
		if loose && i > 0 {
			out = append(out, row{})
		}
		out = append(out, p...)
	}
	return out
}

// measured draws the text (inline Markdown) of n, a list line or a paragraph,
// after mark, wrapped at the room left but no wider than page.TextMeasure.
// A line written "**head**: body" that does not fit on one row is drawn
// as a definition: the head alone (bold, no colon) from the first row,
// wrapped to where it starts, the body under it, one step in
// (page.HeadWord). Neither that nor where the text wraps depends on right
// (what the person wrote on the line), so a comment does not change how
// the line is laid out: right goes at the end of the first row (the head's
// first, for a definition) when it fits beside it, else on rows of its own
// under the line.
func (a *app) measured(indent, extra int, mark text, n *report.Node, base string, right text) []row {
	s := n.Text
	w := max(min(a.room(indent, nil)-extra, page.TextMeasure), 4)
	all := a.inlineOf(n, s, base)
	lns := all.wrap(w)
	// right beside the first row t, or (below) on rows of its own.
	var below []row
	beside := func(t text) text {
		if len(right) == 0 || (a.rightFits(indent, right) && t.width() <= a.room(indent, right)-extra) {
			return right
		}
		below = a.rightRows(right)
		return nil
	}
	if head, body, ok := page.HeadWord(s); ok && len(lns) > 1 {
		hls := a.inline("**"+head+"**", base).wrap(w)
		out := []row{{line: a.compose(false, indent, mark, hls[0], beside(hls[0]))}}
		for _, ln := range hls[1:] {
			out = append(out, row{line: a.compose(false, indent+extra, nil, ln, nil), cont: true})
		}
		for _, ln := range a.inlineOf(n, body, base).wrap(max(w-markW, 4)) {
			out = append(out, row{line: a.compose(false, indent+extra+markW, nil, ln, nil), cont: true})
		}
		return append(out, below...)
	}
	out := []row{{line: a.compose(false, indent, mark, lns[0], beside(lns[0]))}}
	for _, ln := range lns[1:] {
		out = append(out, row{line: a.compose(false, indent+extra, nil, ln, nil), cont: true})
	}
	return append(out, below...)
}

// codeRows is code block n as a line the cursor stops at: its stop (and
// so the cursor) on its first hit or first nonblank row, what the person
// wrote on it at that row's end (code).
func (a *app) codeRows(pv *view, n *report.Node, ind int, base string) []row {
	rs := a.code(n, ind, base, a.right(pv, n))
	if len(rs) == 0 || !pv.lines[n.Key] {
		return rs
	}
	first := 0
	for i, r := range rs {
		if strings.TrimSpace(r.line) != "" {
			first = i
			break
		}
	}
	// A code block is a single stop, but its first row may be many
	// screens away from the match. Point at the first matching piece.
	for i, r := range rs {
		if r.hit {
			first = i
			break
		}
	}
	rs[first].key = n.Key
	rs[first].line = a.lineMark(rs[first].line, n)
	for i := first + 1; i < len(rs); i++ {
		rs[i].cont = true
	}
	return rs
}

// code draws a fenced block. Long lines wrap; a diff is colored, a
// shell in the code colors (page.CodeLines), and any other block in one
// (page.CodeBase), over base (dim in a done item, as an inline code span
// there). right
// goes at the end of the first row that is not blank when it fits there
// beside the code, else on rows of its own under that row: the code is
// wrapped the same either way.
func (a *app) code(n *report.Node, ind int, base string, right text) []row {
	type piece struct {
		ind int
		t   text
	}
	var ps []piece
	match := a.reportFind != "" && page.MatchesLine(n, a.reportFind)
	colored := page.CodeLines(n.Lang, n.Code) // nil: no code colors
	plain := ""                               // the color of the whole block
	if c := page.CodeBase(n.Lang); c != "" {
		plain = base + codePalette[c]
	}
	add := func(ind int, t text) {
		// A row of spaces only takes no color: it must stay blank as drawn
		// (codeRows puts the cursor on the first row that is not).
		if plain != "" && strings.TrimSpace(t.plain()) == "" {
			for i := range t {
				if t[i].st == plain {
					t[i].st = ""
				}
			}
		}
		ps = append(ps, piece{ind, t})
	}
	for i, ln := range n.Code {
		// Tabs as they are drawn (clean: 4 spaces each), so the hang below
		// is counted in the columns the line takes on screen.
		ln = strings.ReplaceAll(ln, "\t", "    ")
		st := plain
		if n.Lang == "diff" {
			switch {
			case strings.HasPrefix(ln, "@@"):
				st = cQuiet
			case strings.HasPrefix(ln, "+"):
				st = cMove
			case strings.HasPrefix(ln, "-"):
				st = cBad
			default:
				st = ""
			}
		}
		// A wrapped line goes on under the code's own first column (past
		// its indentation, and a diff's sign), so it reads as one line.
		room := a.room(ind, nil)
		hang := min(codeHang(ln, n.Lang == "diff"), room/2)
		t := plainText(ln, st)
		if colored != nil {
			t = codeText(colored[i])
		}
		if match {
			t = marked(t, 0, page.Hits(ln, a.reportFind))
		}
		first := t.wrap(room)
		if len(first) <= 1 || hang == 0 {
			for _, w := range first {
				add(ind, w)
			}
			continue
		}
		add(ind, first[0])
		rest := t[len(first[0]):]
		for len(rest) > 0 && rest[0].r == ' ' {
			rest = rest[1:] // the space the line broke at
		}
		for _, w := range rest.wrap(room - hang) {
			add(ind+hang, w)
		}
	}
	var rows, below []row
	letter := a.copyBlocks[n] // while y waits: its letter, on its first row
	for _, p := range ps {
		var mark text
		if letter != "" && strings.TrimSpace(p.t.plain()) != "" {
			mark, letter = copyMark(letter), ""
		}
		var r text
		if len(right) > 0 && strings.TrimSpace(p.t.plain()) != "" {
			if a.rightFits(p.ind, right) && p.t.width() <= a.room(p.ind, right) {
				r = right
			} else {
				below = a.rightRows(right)
			}
			right = nil
		}
		part := row{line: a.compose(false, p.ind, mark, p.t, r)}
		if match {
			for _, cell := range p.t {
				if cell.hit {
					part.hit = true
					break
				}
			}
		}
		rows = append(rows, part)
	}
	return append(rows, below...)
}

// codeText is a line of code in its code colors (page.CodeLines), tabs
// drawn as in code.
func codeText(spans []page.CodeSpan) text {
	var t text
	for _, sp := range spans {
		t = append(t, plainText(strings.ReplaceAll(sp.Text, "\t", "    "), codePalette[sp.Color])...)
	}
	return t
}

// codeHang is where a code line's own text starts: past its leading
// spaces, and for a diff past the sign and the spaces after it (tabs are
// expanded before: see code).
func codeHang(ln string, diff bool) int {
	i := 0
	if diff && len(ln) > 0 && strings.ContainsRune("+- ", rune(ln[0])) {
		i = 1
	}
	for i < len(ln) && (ln[i] == ' ' || ln[i] == '\t') {
		i++
	}
	if i >= len(ln) {
		return 0
	}
	return i
}

// contents is what an opened item shows under itself: the reason of its
// status, its indented lines, and the thoughts written on it.
func (a *app) contents(pv *view, n *report.Node, ind int) []row {
	var rows []row
	// What an item holds is read, so it is in the normal color; only a done
	// item's is faint, like the item.
	base := ""
	if n.Kind == report.KindDone {
		base = dim
	}
	if n.Reason != "" {
		rows = append(rows, a.para(ind, append(plainText("理由: ", dim), a.inlineWithMarks(nil, n.Reason, base, "")...))...)
	}
	// The lines the person hid are left out (shown faint, ⌀, with H).
	body, gap := a.b.ShownBody(n, pv.showHidden)
	for i := 0; i < len(body); i++ {
		b := body[i]
		// A blank line in the text stays one; a small heading always has
		// one above it, unless it comes first.
		if len(rows) > 0 && (gap[b] || b.Head) {
			rows = append(rows, row{})
		}
		switch b.Kind {
		case report.KindPara:
			if b.Head {
				rows = append(rows, a.textRows(pv, b, ind, a.paraText(b, base))...)
			} else {
				rows = append(rows, a.lineRows(pv, b, a.measured(ind, 0, nil, b, base, a.right(pv, b)))...)
			}
		case report.KindCode:
			rows = append(rows, a.codeRows(pv, b, ind+markW, base)...)
		default: // list lines: the run of them up to the next blank line is one list
			j := i + 1
			for j < len(body) && body[j].Kind == b.Kind && !gap[body[j]] && !body[j].Head {
				j++
			}
			rows = append(rows, a.listLines(pv, ind+markW, body[i:j], base)...)
			i = j - 1
		}
	}
	return append(rows, a.thoughtRows(pv, n, ind+markW)...)
}

// thoughtRows is the thoughts written on n, as shown under it when it is
// open: those the AI is not done with, then those done folded into one
// faint line (page.DoneFoldWord): all of them are on the comments screen.
func (a *app) thoughtRows(pv *view, n *report.Node, ind int) []row {
	var rows []row
	id := report.Target(n)
	if id == "" {
		return rows
	}
	var done []*board.Thought
	for _, t := range a.b.State.On(id) {
		if t.Finished() {
			done = append(done, t)
			continue
		}
		rows = append(rows, a.thoughtRow(n, t, ind)...)
	}
	if len(done) > 0 {
		rows = append(rows, a.line(false, ind, plainText("✎", dim), plainText(page.DoneFoldWord(len(done)), dim), nil)...)
	}
	return rows
}

// thoughtRow is thought t on n, as shown under it.
func (a *app) thoughtRow(n *report.Node, t *board.Thought, ind int) []row {
	var rows []row
	word, color := a.statusOf(t)
	for i, l := range strings.Split(strings.TrimSpace(t.Text), "\n") {
		if i == 0 {
			rows = append(rows, a.line(false, ind, plainText("✎", dim), withImages(l, ""), plainText(word, color))...)
		} else {
			rows = append(rows, a.line(false, ind, nil, withImages(l, ""), nil)...)
		}
	}
	if t.Title != "" && t.Title != n.Title() {
		rows = append(rows, a.line(false, ind, nil, plainText("(書いたときは: "+t.Title+")", dim).capped(8*a.textWidth()), nil)...)
	}
	if t.SettledState != "" {
		rows = append(rows, a.line(false, ind, nil, headed(settleHead(t.SettledState), t.Settled).capped(8*a.textWidth()), nil)...)
		if as := a.b.Answers(t); len(as) > 0 {
			rows = append(rows, a.line(false, ind, nil, plainText(answersBrief(as), cStructure).capped(a.textWidth()), nil)...)
		}
	}
	return rows
}

// linkTitle is a Door's title, its one line: where it goes is not drawn
// in the report (the hint line shows it while the cursor is on it: dest),
// so the line is the same wherever the cursor is. A URL that opens makes
// the title itself the link, underlined and a hyperlink where the
// terminal supports it (page.OpensOf); while g waits on it, its digit goes
// before it.
func (a *app) linkTitle(pv *view, n *report.Node, body text) text {
	if page.OpensOf(n.URL) == "" {
		return body
	}
	out := make(text, len(body))
	for i, c := range body {
		if !c.row && c.link == "" {
			// A jump in the title stays the row's, a link out its
			// own URL's: a click on it is not the Door's (as in the
			// browser).
			if !strings.Contains(c.st, ul) {
				c.st += ul
			}
			c.link = n.URL
		}
		out[i] = c
	}
	if a.jumping && n.Key == pv.cur {
		if d := a.b.URLNum(n); d > 0 {
			out = append(plainText(strconv.Itoa(d), bold+cStructure), out...)
		}
	}
	return out
}
