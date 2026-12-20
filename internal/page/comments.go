package page

import (
	"sort"

	"github.com/qawatake/pitboard/internal/board"
	"github.com/qawatake/pitboard/internal/report"
)

// Pending is the comments in the order a list of them shows them (the
// terminal's comments screen, the browser's panel): those the AI has not
// finished yet (newest first), then those finished
// (most recently settled first).
func (b *Board) Pending() []*board.Thought {
	var open, done []*board.Thought
	for i := len(b.State.Thoughts) - 1; i >= 0; i-- {
		t := b.State.Thoughts[i]
		if !t.Finished() {
			open = append(open, t)
		} else {
			done = append(done, t)
		}
	}
	sort.SliceStable(done, func(i, j int) bool { return done[i].SettledN > done[j].SettledN })
	return append(open, done...)
}

// About is the title of the line comment t was written on: as it is now,
// "(報告にもうない行)" when it is gone, and the title it had when written
// if that differs. "" for a comment on no line.
func (b *Board) About(t *board.Thought) string {
	if t.ID == "" {
		return ""
	}
	now, then := b.titles(t)
	about := now
	if now == "" {
		about = MsgGoneLine
	}
	if then != "" {
		about += aboutThen + then + ")"
	}
	return about
}

// MsgGoneLine is what About says of a line no longer in the report;
// aboutThen begins the title a line had when the comment was written.
const (
	MsgGoneLine = "(報告にもうない行)"
	aboutThen   = " (書いたときは: "
)

// MaxJumps is how many places g letters (a to z but g, which is g g).
const MaxJumps = 25

// Jump is a place g goes to: a notice, a Section, a top-level Fold
// (Node), or a marked line (Line: a mark on the row or from its children),
// with the Folds (and the Item) to open to show it.
type Jump struct {
	Node       *report.Node
	Line       bool
	Folds      []*report.Node
	ClosedOnly bool // a mark from inside: only when this row is visible and closed
}

// Jumps is where the person can go straight to: each notice (first, as
// they are shown above the page) and the marked lines in it, then in the
// order of the report each Section, each top-level Fold, and the marked
// lines (including closed parents showing a mark from inside), every one
// of them (a viewer letters the first MaxJumps). A notice or Fold whose
// own row is marked is one place. Hidden ones only with showHidden, and
// not a Section whose lines are all hidden.
func (b *Board) Jumps(showHidden bool) []Jump {
	var out []Jump
	for _, notices := range []bool{true, false} {
		for _, n := range b.Report.Nodes {
			if (n.Kind == report.KindNotice) != notices {
				continue
			}
			if !showHidden && (b.IsHidden(n) || (n.Kind == report.KindSection && b.allHidden(n.Kids))) {
				continue
			}
			place := false
			switch n.Kind {
			case report.KindNotice, report.KindSection, report.KindDetails:
				out, place = append(out, Jump{Node: n}), true
			}
			for _, l := range b.linesIn([]*report.Node{n}, showHidden) {
				if place && l.Node == n {
					continue
				}
				closedOnly := l.Mark == MarkNone && !l.You
				if closedOnly {
					kind := kinds[l.Node.Kind]
					if (kind != KindFold && kind != KindItem) || b.MarkOf(l.Node) == MarkNone {
						continue
					}
				}
				out = append(out, Jump{Node: l.Node, Line: true, Folds: l.Folds, ClosedOnly: closedOnly})
			}
		}
	}
	return out
}

// CommentGoRefusal explains why a comment cannot be followed to its line.
func (b *Board) CommentGoRefusal(t *board.Thought, showHidden bool) string {
	if t.ID == "" {
		return MsgGoNoLine
	}
	f, ok := b.Follow(t.ID)
	if !ok {
		return MsgGoGone
	}
	if f.Hidden && !showHidden {
		return MsgLinkHidden
	}
	return ""
}

// Answer is a row the AI wrote for a comment (board.Thought.Rows), as a
// jump under what it wrote on the comment.
type Answer struct {
	ID    string
	Title string
}

// AnswerArrow begins each answer row's title: where the answer went.
const AnswerArrow = "→ "

// Answers is the rows the AI wrote for t that the report still has, in
// the order it wrote them (at most 9: g and a digit goes to one).
func (b *Board) Answers(t *board.Thought) []Answer {
	var out []Answer
	for _, id := range t.Rows {
		n := report.ByID(b.Report.Nodes, id)
		if n == nil {
			continue
		}
		out = append(out, Answer{ID: id, Title: report.PlainOf(n.Title())})
		if len(out) == 9 {
			break
		}
	}
	return out
}
