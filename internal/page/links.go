package page

import (
	"strings"

	"github.com/qawatake/pitboard/internal/report"
)

// Row links: the AI may write [text](#id) in a line's title or contents to
// point at another row of the report (an answer that says the work is
// queued links to that work). check refuses a target no row has; one that
// went since is drawn as plain text.
//
// In goto mode (g) the links of the cursor's line are numbered 1 to 9, in
// the order they appear (title, then contents): the digit goes there,
// opening the Folds around it. Every jump g makes (a letter or a digit)
// remembers where it came from; - in goto mode goes back.

// MaxLinks is how many links of a line get a digit.
const MaxLinks = 9

// Link is a row link of a line, and the digit g follows it with. A
// Link's own URL (an outside link: the title itself) is one too, with URL
// set and no Target: the digit opens it (SPEC.md: 外へのリンク).
type Link struct {
	Text   string
	Target string
	URL    string `json:",omitempty"`
	Opens  Opens  `json:",omitempty"` // how URL opens (OpensOf)
	Num    int
}

// Known says whether a row with id target is in the report.
func (b *Board) Known(target string) bool {
	return target != "" && report.ByID(b.Report.Nodes, target) != nil
}

// LinksOf is n's row links whose target is in the report, in order (its
// title, then its contents), one per target (a second link to the same
// row is the same link), the first MaxLinks numbered. A link to n itself
// is left out. A Link whose URL opens leads with that URL (its title is
// the link).
func (b *Board) LinksOf(n *report.Node) []Link {
	if n == nil || n.Inner {
		return nil // a line of a body: its links are its row's
	}
	var out []Link
	if o := OpensOf(n.URL); n.Kind == report.KindLink && o != "" {
		out = append(out, Link{Text: report.PlainOf(n.Text), URL: n.URL, Opens: o})
	}
	seen := map[string]bool{}
	add := func(text string) {
		for _, l := range report.RowLinks(text) {
			if b.Known(l.Target) && l.Target != n.ID && !seen[l.Target] {
				seen[l.Target] = true
				out = append(out, Link{Text: report.PlainOf(l.Text), Target: l.Target})
			}
		}
	}
	add(n.Text)
	var walk func(ns []*report.Node)
	walk = func(ns []*report.Node) {
		for _, c := range ns {
			add(c.Text)
			walk(c.Subs)
		}
	}
	walk(n.Body)
	for i := range out {
		if i < MaxLinks {
			out[i].Num = i + 1
		}
	}
	return out
}

// LinkNums is, by target, the digit of each of n's links (for drawing it
// before the link while g waits).
func (b *Board) LinkNums(n *report.Node) map[string]int {
	out := map[string]int{}
	for _, l := range b.LinksOf(n) {
		if l.Num > 0 && l.Target != "" {
			out[l.Target] = l.Num
		}
	}
	return out
}

// LinkIndex is which of links digit r follows (-1: none).
func LinkIndex(r rune, links []Link) int {
	for i, l := range links {
		if l.Num > 0 && r == rune('0'+l.Num) {
			return i
		}
	}
	return -1
}

// Follow is what going to a row takes: the row's key (the cursor's
// line) and the Folds around it to open, outermost first.
type Follow struct {
	Key  string
	Open []string
	// Hidden: the row (or a Fold around it) is hidden by the person; it is
	// on screen only while hidden lines are shown.
	Hidden bool
}

// Follow is how to go to the line whose target (report.Target: its id,
// for a Fold without one its title, for a line of text the row it is in
// and what it says) is target (false: no such line). For a line in an
// opened body, the line whose body it is opens too.
func (b *Board) Follow(target string) (Follow, bool) {
	if target == "" {
		return Follow{}, false
	}
	var found *report.Node
	report.WalkDeep(b.Report.Nodes, func(n *report.Node) {
		if found == nil && report.Target(n) == target && Stops(n) {
			found = n
		}
	})
	if found == nil {
		return Follow{}, false
	}
	f := Follow{Key: found.Key, Hidden: b.IsHidden(found)}
	for c, u := found, found.Up; u != nil; c, u = u, u.Up {
		if u.Kind == report.KindDetails || (c.Inner && !u.Inner && u.Kind != report.KindPlain) {
			f.Open = append([]string{u.Key}, f.Open...)
		}
		f.Hidden = f.Hidden || b.IsHidden(u)
	}
	return f, true
}

// LinkHintMax is how many characters of the target's title the g 1 hint
// keeps.
const LinkHintMax = 16

// Words of row links.
const (
	MsgLinkHidden = "隠した行です。H で表示すると行けます"
	WordBack      = "戻る"
	// WordTop is what g g does, in the list while g waits.
	WordTop = "先頭"
	// Why enter on a comment (the terminal's comments screen) does not go
	// to its line: it is on none, or the line is gone from the report.
	MsgGoNoLine = "宛先なしのコメントです。行はありません"
	MsgGoGone   = "その行は報告にもうありません"
)

// URLNum is the digit of n's own URL (a Link's), 0 none.
func (b *Board) URLNum(n *report.Node) int {
	for _, l := range b.LinksOf(n) {
		if l.URL != "" {
			return l.Num
		}
	}
	return 0
}

// LinkHintWord is the hint for a line with exactly one link: where g 1
// goes (the target's title, cut to max cells' worth of characters), after
// → for a row, ↗ for an outside link (a Link's URL).
func (b *Board) LinkHintWord(l Link, max int) string {
	arrow := "→ "
	if l.URL != "" {
		arrow = "↗ "
	}
	return arrow + b.LinkWord(l, max)
}

// LinkWord is LinkHintWord without the arrow.
func (b *Board) LinkWord(l Link, max int) string {
	t := l.Text
	if n := report.ByID(b.Report.Nodes, l.Target); l.Target != "" && n != nil {
		t = report.PlainOf(n.Title())
	}
	r := []rune(strings.Join(strings.Fields(t), " "))
	if max > 1 && len(r) > max {
		r = append(r[:max-1], '…')
	}
	return string(r)
}

// Words of outside links.
const (
	// ArrowOut marks an outside link (a Link's URL) where g lists it.
	ArrowOut = "↗"
	// MsgOpenFailed is said when the viewer could not start the command
	// that opens a URL (open, xdg-open).
	MsgOpenFailed = "開けませんでした: "
)
