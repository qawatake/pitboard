package page

import (
	"fmt"
	"strings"

	"github.com/qawatake/pitboard/internal/report"
)

// Copying code: y copies the code of the cursor's line to the clipboard,
// exactly as report.md has it: a Code block's lines joined with "\n" (tabs
// kept, the <Code> tag's indentation already gone), or an inline code
// span's text without its backticks. With one piece of code, y copies it
// at once; with more, each gets a letter (JumpLetter, as g's places) and
// the next key picks one (esc, or any key no piece has, leaves).

// Code is a piece of code y can copy.
type Code struct {
	// Key is the line it is on (report.Node.Key); Span which of that
	// line's code spans it is (0 the first; -1: the line is a Code block).
	Key  string
	Span int
	Text string
	// Inner: in the contents of the row (an Item's or Notice's contents, a
	// Fold's own text, an Ask's options): on screen only while the row
	// is open.
	Inner bool         `json:",omitempty"`
	Node  *report.Node `json:"-"`
	// Letter picks it while y waits (JumpLetter: the first MaxJumps).
	Letter string `json:",omitempty"`
}

// Words of copying.
const (
	// WordCopy is y on the keys list and the copy button.
	WordCopy = "コピー"
	// MsgNoCode refuses y on a line with no code (on screen).
	MsgNoCode = "この行にコピーできるコードはありません"
	// MsgCopyFailed heads why the browser could not copy (its clipboard
	// refused). The terminal always says MsgCopied: OSC 52 went.
	MsgCopyFailed = "コピーできませんでした: "
)

// MsgCopiedN says how many lines were copied (%d: a screen that cannot
// call MsgCopied fills it in).
const MsgCopiedN = "コピーしました (%d 行)"

// MsgCopied says text was copied: how many lines.
func MsgCopied(text string) string {
	return fmt.Sprintf(MsgCopiedN, strings.Count(text, "\n")+1)
}

// BlockText is what copying Code block n puts on the clipboard.
func BlockText(n *report.Node) string { return strings.Join(n.Code, "\n") }

// CodesOf is the code y copies on n, the cursor's line, lettered, in the
// order it is drawn: on a row (an Item, Ask, Door, Notice or Fold), the code in its
// title, then in the lines it holds (Inner; the same lines whose links g
// numbers: page.LinkRow); on any other line, a Code block or a line of
// text, its own only. The lines of its contents the person hid have none
// while hidden lines are not shown (showHidden false).
func (b *Board) CodesOf(n *report.Node, showHidden bool) []Code {
	if n == nil {
		return nil
	}
	var out []Code
	add := func(line *report.Node, inner bool) {
		if line.Kind == report.KindCode {
			out = append(out, Code{Key: line.Key, Span: -1, Text: BlockText(line), Inner: inner, Node: line})
			return
		}
		for i, s := range CodeSpans(line) {
			out = append(out, Code{Key: line.Key, Span: i, Text: s, Inner: inner, Node: line})
		}
	}
	add(n, false)
	if part(n) {
		b.walkCodes(n, showHidden, add)
	}
	for i := range out[:min(len(out), MaxJumps)] {
		out[i].Letter = JumpLetter(i)
	}
	return out
}

// walkCodes gives add the lines row n holds (its contents, a Fold's own
// text, an Ask's options), as on screen.
func (b *Board) walkCodes(n *report.Node, showHidden bool, add func(line *report.Node, inner bool)) {
	var walk func(ns []*report.Node)
	walk = func(ns []*report.Node) {
		for _, c := range ns {
			if part(c) || c.Kind == report.KindSection {
				continue // a part in a Fold: a row of its own
			}
			if !showHidden && report.ContentLine(c) && b.IsHidden(c) {
				continue
			}
			add(c, true)
			walk(c.Subs)
		}
	}
	walk(n.Body)
	walk(n.Kids)
}

// CodeSpans is the text of each inline code span of n's line, in order, as
// a screen draws them (Spans of its text; a line written "**head**: body"
// has them in its body).
func CodeSpans(n *report.Node) []string {
	s := n.InlineText()
	if (n.Kind == report.KindPara && !n.Head) || n.Kind == report.KindPlain {
		if _, body, ok := HeadWord(n.Text); ok {
			s = body
		}
	}
	var out []string
	for _, sp := range Spans(s) {
		if sp.Style == StyleCode {
			out = append(out, sp.Text)
		}
	}
	return out
}

// ShownCodes is cs as on screen: without the Inner ones when the row is
// closed. The letters stay: a row's own code comes before what it holds,
// so they are a b c … either way.
func ShownCodes(cs []Code, open bool) []Code {
	var out []Code
	for _, c := range cs {
		if !c.Inner || open {
			out = append(out, c)
		}
	}
	return out
}

// CodeIndex is which of cs letter r picks (-1: none).
func CodeIndex(r rune, cs []Code) int {
	for i, c := range cs {
		if c.Letter != "" && c.Letter == string(r) {
			return i
		}
	}
	return -1
}

// CodeTitle is what the list of pieces calls c: its first line that is
// not blank.
func CodeTitle(c Code) string {
	for _, l := range strings.Split(c.Text, "\n") {
		if t := strings.TrimSpace(l); t != "" {
			return t
		}
	}
	return ""
}
