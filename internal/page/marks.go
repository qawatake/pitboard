package page

import (
	"slices"

	"github.com/qawatake/pitboard/internal/board"
	"github.com/qawatake/pitboard/internal/report"
)

// Two marks keep the person from losing track of what wants them:
//
//	MarkWaiting  an Ask not answered yet (on what it says now): no option
//	             chosen and no comment written on it
//	MarkNew      unread: the AI marked the line look="y", or wrapped
//	             lines of text in <Look> (report.Look), and the person
//	             has not looked at what it says now
//
// A Look is unread as one: its first line in view (LookHead) gets the ●,
// the others a bar (LookBar), and the Item (or Fold) it is in gets the ●
// on its row too, as a Fold gets what it holds.
//
// Only the person says a line is read: by answering it, writing on it,
// hiding it, Read or ReadAll (never by looking or opening). What a line says is
// its ViewKey; the keys looked at are kept, hashed, in the board's viewed
// file (never sent to the AI).

// Mark is the mark a line gets.
type Mark int

const (
	MarkNone Mark = iota
	MarkNew
	MarkWaiting
)

// ViewKey is what a line says, for "unread" (board.ViewKey).
func ViewKey(n *report.Node) string { return board.ViewKey(n) }

// Waiting says whether n is an Ask with no answer on what it says now:
// neither an option chosen nor a comment written on it.
func (b *Board) Waiting(n *report.Node) bool {
	if n.ID == "" || n.Kind != report.KindQuestion {
		return false
	}
	sig := n.Sig()
	if e, ok := b.State.React[n.ID]; ok && e.Line == sig {
		return false
	}
	for _, t := range b.State.On(n.ID) {
		if t.Line == sig {
			return false
		}
	}
	return true
}

// IsNew says whether n is unread: the AI asked for it to be read
// (look="y") and the person has not looked at what it says now.
func (b *Board) IsNew(n *report.Node) bool {
	if n.Look != "y" || b.Store == nil {
		return false
	}
	k := ViewKey(n)
	return k != "" && !b.Viewed[board.HashKey(k)]
}

// lineHidden says whether line n is out of view for being hidden: n
// itself, or a list line it is nested under.
func (b *Board) lineHidden(n *report.Node) bool {
	for u := n; u != nil; u = u.Up {
		if b.IsHidden(u) {
			return true
		}
		if u.Kind != report.KindPlain {
			return false
		}
	}
	return false
}

// LookHead is the first line of Look l in view: where its ● goes, and
// where space takes the cursor. nil when none is (its lines, or the row
// it is in, hidden).
func (b *Board) LookHead(l *report.Look) *report.Node {
	for u := l.Row; u != nil; u = u.Up {
		if b.IsHidden(u) {
			return nil
		}
	}
	for _, n := range l.Lines {
		if !b.lineHidden(n) {
			return n
		}
	}
	return nil
}

// LookNew says whether Look l is unread: the person has not read what it
// says now (and it is in view).
func (b *Board) LookNew(l *report.Look) bool {
	if l == nil || b.Store == nil || b.LookHead(l) == nil {
		return false
	}
	return !b.Viewed[board.HashKey(l.Key)]
}

// LookBar says whether line n is in an unread Look and not its first line
// in view: it gets a bar (│) in the mark's column, so the person sees how
// far the Look goes.
func (b *Board) LookBar(n *report.Node) bool {
	return b.MarkOf(n) == MarkNew && n.Wrap != nil && b.LookHead(n.Wrap) != n
}

// MarkViewed records that the person looked at ns (and the Looks they are
// in), and returns the hashes that were not recorded before.
func (b *Board) MarkViewed(ns ...*report.Node) []string {
	if !b.CanWrite() {
		return nil
	}
	var hs []string
	for _, n := range ns {
		if n == nil {
			continue
		}
		ks := []string{ViewKey(n)}
		if n.Wrap != nil {
			ks = append(ks, n.Wrap.Key)
		}
		for _, k := range ks {
			if k == "" {
				continue
			}
			h := board.HashKey(k)
			if !b.Viewed[h] {
				b.Viewed[h] = true
				hs = append(hs, h)
			}
		}
	}
	if err := b.Store.AddViewed(hs); err == nil {
		b.viewedMod = ModTime(b.Store.ViewedPath())
	}
	return hs
}

// MarkOf is the mark n gets. A Fold gets the strongest mark of what it
// holds, open or not. Hidden lines get none.
func (b *Board) MarkOf(n *report.Node) Mark {
	if b.IsHidden(n) {
		return MarkNone
	}
	if n.Kind == report.KindDetails {
		m := MarkNone
		if b.IsNew(n) {
			m = MarkNew
		}
		var rec func(ns []*report.Node)
		rec = func(ns []*report.Node) {
			for _, c := range ns {
				if m == MarkWaiting || b.IsHidden(c) {
					continue
				}
				m = max(m, b.MarkOf(c))
				if c.Kind == report.KindSection {
					rec(c.Kids)
				}
			}
		}
		rec(n.Kids)
		if m == MarkNone && len(b.UnreadIn(n)) > 0 {
			m = MarkNew // a Look in it (in a line of text, or an Item's)
		}
		return m
	}
	switch {
	case b.Waiting(n):
		return MarkWaiting
	case len(b.UnreadIn(n)) > 0:
		return MarkNew
	}
	return MarkNone
}

// ownMark is the mark of n's row itself, without what it holds (a Fold's
// lines, an Item's Looks): what space goes to and the counts count.
func (b *Board) ownMark(n *report.Node) Mark {
	switch {
	case b.IsHidden(n):
		return MarkNone
	case b.Waiting(n):
		return MarkWaiting
	case b.IsNew(n):
		return MarkNew
	}
	return MarkNone
}

// UnreadIn is what makes n's MarkNew: n if unread; for a line of text, n
// if its Look is unread; for an Item, the first line of each unread Look
// in it; and for a Fold, the unread lines it holds (not hidden ones, nor
// ones waiting) and the first line of each unread Look in it. Marking them
// viewed (MarkViewed) reads them all.
func (b *Board) UnreadIn(n *report.Node) []*report.Node {
	if b.IsHidden(n) {
		return nil
	}
	var out []*report.Node
	if b.IsNew(n) {
		out = append(out, n)
	}
	looks := func(ls []*report.Look) {
		for _, l := range ls {
			if b.LookNew(l) {
				out = append(out, b.LookHead(l))
			}
		}
	}
	switch {
	case n.Wrap != nil:
		if !b.lineHidden(n) && b.LookNew(n.Wrap) {
			out = append(out, n)
		}
	case n.Kind == report.KindDetails:
		var rec func(ns []*report.Node)
		rec = func(ns []*report.Node) {
			for _, c := range ns {
				if b.IsHidden(c) {
					continue
				}
				if c.Kind != report.KindSection && !b.Waiting(c) && b.IsNew(c) {
					out = append(out, c)
				}
				if c.Kind == report.KindSection || c.Kind == report.KindDetails {
					rec(c.Kids)
				}
			}
		}
		rec(n.Kids)
		looks(report.Looks(n.Kids)) // in its text, and in the Items it holds
	case n.Kind != report.KindQuestion && n.Kind != report.KindDoor:
		looks(report.LooksIn(n)) // an Item's
	}
	return out
}

// Marked is a line the person can be taken to, in the order of the page,
// with its mark and the lines to open to show it: the Folds around it,
// and for a line of an Item's body, the Item.
type Marked struct {
	Node  *report.Node
	Mark  Mark
	You   bool // an Item with wait="you" (not a mark, but a place to go)
	Folds []*report.Node
}

// Lines is every row that can be marked or pointed at once Folds are
// open, and the first line of each unread Look, in the order of the page
// (notices where they are written), with its mark: what "next marked
// line" walks through. Hidden lines are left out unless showHidden, and
// so is what is inside an Ask. A Fold's or an Item's own mark here is
// only its own unread; what it holds counts on its own.
func (b *Board) Lines(showHidden bool) []Marked { return b.linesIn(b.Report.Nodes, showHidden) }

// UnreadLines is the lines of ns (a report, perhaps not the one on screen)
// marked unread: a look="y" row, and the first line in view of a Look.
func (b *Board) UnreadLines(ns []*report.Node) []Marked {
	return slices.DeleteFunc(b.linesIn(ns, false), func(l Marked) bool { return l.Mark != MarkNew })
}

// linesIn is Lines of the report's lines ns (and what they hold).
func (b *Board) linesIn(top []*report.Node, showHidden bool) []Marked {
	var out []Marked
	var rec func(ns []*report.Node, folds []*report.Node)
	rec = func(ns []*report.Node, folds []*report.Node) {
		for _, n := range ns {
			if !showHidden && (b.IsHidden(n) || (n.Kind == report.KindSection && b.allHidden(n.Kids))) {
				continue
			}
			if report.Row(n) && n.Key != "" {
				m := b.ownMark(n)
				if b.headOfNew(n) {
					m = max(m, MarkNew)
				}
				you := n.Wait == "you" && !b.IsHidden(n)
				out = append(out, Marked{Node: n, Mark: m, You: you, Folds: folds})
			} else if b.headOfNew(n) {
				out = append(out, Marked{Node: n, Mark: MarkNew, Folds: folds})
			}
			inner := folds
			if n.Kind == report.KindDetails || len(n.Body) > 0 {
				inner = append(append([]*report.Node{}, folds...), n)
			}
			b.looksUnder(n.Subs, folds, &out)
			if n.Kind != report.KindNotice {
				b.looksUnder(n.Body, inner, &out)
			}
			switch n.Kind {
			case report.KindSection:
				rec(n.Kids, folds)
			case report.KindDetails:
				rec(n.Kids, inner)
			}
		}
	}
	rec(top, nil)
	return out
}

// headOfNew says whether n is the first line in view of an unread Look.
func (b *Board) headOfNew(n *report.Node) bool {
	return n.Wrap != nil && b.LookNew(n.Wrap) && b.LookHead(n.Wrap) == n
}

// looksUnder adds to out the first line of each unread Look among lines
// ns (of a body, or nested under a list line) and the lines nested under
// them, with the lines to open on the way (folds).
func (b *Board) looksUnder(ns []*report.Node, folds []*report.Node, out *[]Marked) {
	for _, n := range ns {
		if b.headOfNew(n) {
			*out = append(*out, Marked{Node: n, Mark: MarkNew, Folds: folds})
		}
		b.looksUnder(n.Subs, folds, out)
	}
}

// allHidden says whether every one of ns is hidden (a Section whose lines
// are all hidden is not shown at all).
func (b *Board) allHidden(ns []*report.Node) bool {
	for _, n := range ns {
		if !b.IsHidden(n) {
			return false
		}
	}
	return len(ns) > 0
}

// Counts is how many lines are waiting, and how many are unread (and not
// waiting), in the whole report (with showHidden, also what hidden Folds
// hold).
func (b *Board) Counts(showHidden bool) (waiting, unread int) {
	if b.Store == nil {
		return 0, 0
	}
	for _, l := range b.Lines(showHidden) {
		switch l.Mark {
		case MarkWaiting:
			waiting++
		case MarkNew:
			unread++
		}
	}
	return
}

// AnyMarked says whether there is a marked line (or one waiting on the
// person) to go to.
func (b *Board) AnyMarked(showHidden bool) bool {
	if b.Store == nil {
		return false
	}
	for _, l := range b.Lines(showHidden) {
		if l.Mark != MarkNone || l.You {
			return true
		}
	}
	return false
}
