package page

import (
	"fmt"
	"strings"
	"time"

	"github.com/qawatake/pitboard/internal/report"
)

// Jumps: the AI may write [text](#id) in a line's title or contents to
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

// Link is a link of a line, and the digit g follows it with: a jump
// (Target), or an outside link (URL, no Target: the digit opens it,
// SPEC.md: Door の url). An outside link is a Door's own URL (its title)
// or one written in the text, [title](url) (InText).
type Link struct {
	Text   string
	Target string
	URL    string `json:",omitempty"`
	Opens  Opens  `json:",omitempty"` // how URL opens (OpensOf)
	InText bool   `json:",omitempty"`
	Num    int
}

// Known says whether a row with id target is in the report.
func (b *Board) Known(target string) bool {
	return target != "" && report.ByID(b.Report.Nodes, target) != nil
}

// LinkRow is the row whose links n's are (SPEC.md: 数字の単位): a part
// (an Item, Ask, Door, Notice or Fold) for itself and the lines of text
// it holds (an Item's or a Notice's contents, a Fold's own text, an Ask's
// options); n itself for a line of text in no part (the title, a
// Section's heading, a line in a Section or at the top, and each line
// nested under it). g numbers the same links, with the same digits,
// wherever in the row the cursor is.
func LinkRow(n *report.Node) *report.Node {
	if n == nil || part(n) {
		return n
	}
	for u := n.Up; u != nil; u = u.Up {
		if part(u) {
			return u
		}
		if u.Kind == report.KindSection {
			break
		}
	}
	return n
}

// part says whether n is a part whose lines of text are its links' row
// (LinkRow).
func part(n *report.Node) bool {
	switch n.Kind {
	case report.KindTodo, report.KindDoing, report.KindDone, report.KindQuestion,
		report.KindDoor, report.KindNotice, report.KindDetails:
		return true
	}
	return false
}

// OwnLine says whether n is a line of its row's text, not the row's own
// line (LinkRow): where it goes, and the g 1 hint, are its own links'.
func OwnLine(n *report.Node) bool { return n != nil && LinkRow(n) != n }

// LinksOf is n's links (those of its row: LinkRow), in order (its
// title, then the lines of text it holds): jumps
// whose target is in the report (a jump to n itself is left out), and
// links out that open; the first MaxLinks numbered. Each is counted as
// it is seen: two to the same place are two links (two digits, opening
// the same thing). A Door whose URL opens leads with that URL (its title
// is the link). The lines of its contents the person hid have none while
// hidden lines are not shown (showHidden false).
func (b *Board) LinksOf(n *report.Node, showHidden bool) []Link {
	out, _ := b.links(n, showHidden)
	return out
}

// LinkNums is the digits of n's links as they are drawn (while g waits):
// by line (n itself for its title, and each line of its contents), the
// digit of each of its inline links (report.InlineLinks: the link spans
// of page.Spans, in order), 0 for one that has none. A line with a head
// word (HeadWord) has the same links in its body: the head holds none.
func (b *Board) LinkNums(n *report.Node, showHidden bool) map[*report.Node][]int {
	_, nums := b.links(n, showHidden)
	return nums
}

// links is LinksOf and LinkNums.
func (b *Board) links(n *report.Node, showHidden bool) ([]Link, map[*report.Node][]int) {
	if n = LinkRow(n); n == nil {
		return nil, nil
	}
	var out []Link
	nums := map[*report.Node][]int{}
	num := func() int {
		if len(out) <= MaxLinks {
			return len(out)
		}
		return 0
	}
	if o := OpensOf(n.URL); n.Kind == report.KindDoor && o != "" {
		out = append(out, Link{Text: report.PlainOf(n.Text), URL: n.URL, Opens: o})
		out[0].Num = num()
	}
	add := func(line *report.Node) {
		ls := report.InlineLinks(line.InlineText())
		ds := make([]int, len(ls))
		for i, l := range ls {
			if id, row := strings.CutPrefix(l.URL, "#"); row {
				if !b.Known(id) || id == n.ID {
					continue
				}
				out = append(out, Link{Text: report.PlainOf(l.Text), Target: id})
			} else if o := OpensOf(l.URL); o != "" {
				out = append(out, Link{Text: report.PlainOf(l.Text), URL: l.URL, Opens: o, InText: true})
			} else {
				continue
			}
			ds[i] = num()
			out[len(out)-1].Num = ds[i]
		}
		if len(ls) > 0 {
			nums[line] = ds
		}
	}
	add(n)
	if !part(n) {
		return out, nums // a line of text in no part: its own text only
	}
	var walk func(ns []*report.Node)
	walk = func(ns []*report.Node) {
		for _, c := range ns {
			if part(c) || c.Kind == report.KindSection {
				continue // a part in a Fold: a row of its own
			}
			if !showHidden && report.ContentLine(c) && b.IsHidden(c) {
				continue // not on screen: no digit (and its nested lines with it)
			}
			add(c)
			walk(c.Subs)
		}
	}
	walk(n.Body)
	walk(n.Kids) // a Fold's own text, an Ask's options
	return out, nums
}

// LineLinks is the links of n's row (LinksOf) on n itself: all of them on
// the row's own line, those of n's text on a line of the row's text
// (OwnLine).
func (b *Board) LineLinks(n *report.Node, showHidden bool) []Link {
	out, nums := b.links(n, showHidden)
	if !OwnLine(n) {
		return out
	}
	var mine []Link
	k := 0
	for _, d := range nums[n] {
		if d == 0 {
			continue
		}
		for k < len(out) && out[k].Num != d {
			k++
		}
		if k < len(out) {
			mine = append(mine, out[k])
		}
	}
	return mine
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

// TopWithin is how soon after the first g the second must come for g g
// to go to the top of the report (at TopWithin exactly, it still does).
// A g after it leaves goto mode doing nothing, so g can be tried twice on
// its own; and from then on the list while g waits no longer shows g 先頭.
// The terminal and the browser (given it with the page) use this one
// value. It is not SettleDelay: the two are apart.
const TopWithin = 500 * time.Millisecond

// LinkHintMax is how many characters of the target's title the g 1 hint
// keeps.
const LinkHintMax = 16

// Words of jumps.
const (
	MsgLinkHidden = "隠した行です。H で表示すると行けます"
	WordBack      = "戻る"
	// WordTop is what g g does, in the list while g waits.
	WordTop = "先頭"
	// WordGoAnswer: g then a digit, on a comment, goes to that row the
	// AI wrote for it.
	WordGoAnswer = "答えの行へ"
	// Why enter on a comment (the terminal's comments screen) does not go
	// to its line: it is on none, or the line is gone from the report.
	MsgGoNoLine = "宛先なしのコメントです。行はありません"
	MsgGoGone   = "その行は報告にもうありません"
)

// URLNum is the digit of n's own URL (a Door's), 0 none.
func (b *Board) URLNum(n *report.Node) int {
	for _, l := range b.LinksOf(n, true) { // a Door's own URL comes first
		if l.URL != "" && !l.InText {
			return l.Num
		}
	}
	return 0
}

// LinkHintWord is the hint for a line with exactly one link: where g 1
// goes (the target's title, cut to max cells' worth of characters), after
// → for a row, ↗ for an outside link (a Door's URL).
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

// Dest is where a line goes, for the left of the hint line (a browser's
// status line; SPEC.md: 行き先): a Door's path or URL, or the one link
// out written in the line; with more than one, only how many (Word: the
// g list shows each).
type Dest struct {
	Path  string `json:",omitempty"`
	URL   string `json:",omitempty"`
	Opens Opens  `json:",omitempty"` // how URL opens (OpensOf; "" it does not)
	Word  string `json:",omitempty"`
}

// DestOf is where n goes (nil: nowhere to show). A Door's is its own path
// or URL. A line of a row's text (OwnLine) goes where its own links out
// do (the row's other lines are not on it).
func (b *Board) DestOf(n *report.Node, showHidden bool) *Dest {
	if n == nil {
		return nil
	}
	if OwnLine(n) {
		var out []Dest
		for _, l := range report.InlineLinks(n.Text) {
			if o := OpensOf(l.URL); o != "" {
				out = append(out, Dest{URL: l.URL, Opens: o})
			}
		}
		switch len(out) {
		case 0:
			return nil
		case 1:
			return &out[0]
		}
		return &Dest{Word: fmt.Sprintf(WordLinksOut, len(out))}
	}
	if n.Kind == report.KindDoor {
		if n.Path == "" && n.URL == "" {
			return nil
		}
		return &Dest{Path: n.Path, URL: n.URL, Opens: OpensOf(n.URL)}
	}
	var out []Link
	for _, l := range b.LinksOf(n, showHidden) {
		if l.InText {
			out = append(out, l)
		}
	}
	switch len(out) {
	case 0:
		return nil
	case 1:
		return &Dest{URL: out[0].URL, Opens: out[0].Opens}
	}
	return &Dest{Word: fmt.Sprintf(WordLinksOut, len(out))}
}

// Words of outside links.
const (
	// ArrowOut marks an outside link (a Door's URL) where g lists it.
	ArrowOut = "↗"
	// MsgOpenFailed is said when the viewer could not start the command
	// that opens a URL (open, xdg-open).
	MsgOpenFailed = "開けませんでした: "
	// WordLinksOut is where a line with more than one link out goes, at
	// the left of the hint line (Dest).
	WordLinksOut = "g で %d つのリンク"
)
