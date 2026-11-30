package report

import (
	"regexp"
	"strings"
)

// Names in lowercase belong to the inline grammar. The part parser takes
// its own names (including case errors) before handing text to this one.
const markTagPattern = `</?[a-z][a-z0-9-]*(?:[ \t]+[^<>\n]*)?/?>`

var markTag = regexp.MustCompile(markTagPattern)

// ContainsMarkTag reports whether a text contains a lowercase tag of the inline grammar.
func ContainsMarkTag(s string) bool { return markTag.MatchString(s) }

var markKinds = map[string]PieceKind{
	"<kbd>": PieceKey, "<ok>": PieceOK, "<warn>": PieceWarn,
	"<bad>": PieceBad, "<quiet>": PieceQuiet,
}

// Consume the whole pair, including any invalid nested markup, so links
// inside a rejected mark cannot get a click target or a jump number.
func readMark(s string, openEnd int) (Piece, int) {
	open := s[:openEnd]
	if strings.HasPrefix(open, "</") || strings.HasSuffix(open, "/>") {
		return Piece{Kind: PieceInvalid, Text: open}, openEnd
	}
	depth := 1
	for pos := openEnd; pos < len(s); {
		m := markTag.FindStringIndex(s[pos:])
		if m == nil {
			break
		}
		start, end := pos+m[0], pos+m[1]
		tag := s[start:end]
		if strings.HasPrefix(tag, "</") {
			depth--
			if depth == 0 {
				body := s[openEnd:start]
				kind, known := markKinds[open]
				if known && tag == "</"+open[1:] && !strings.ContainsAny(body, "<\n") && !strings.Contains(body, "**") && !ReInline.MatchString(body) {
					return Piece{Kind: kind, Text: body}, end
				}
				return Piece{Kind: PieceInvalid, Text: s[:end]}, end
			}
		} else if !strings.HasSuffix(tag, "/>") {
			depth++
		}
		pos = end
	}
	return Piece{Kind: PieceInvalid, Text: s}, len(s)
}

// InlineText removes the structural ** of a small heading containing marks.
// The heading itself supplies its style. Ordinary inline bold stays a leaf.
func (n *Node) InlineText() string {
	if n.Head && reSubHead.MatchString(n.Text) && markTag.MatchString(n.Text) {
		return n.Text[2 : len(n.Text)-2]
	}
	return n.Text
}

type sourceLine struct {
	number int
	text   string
	end    int
}

func (p *reportParser) record(n *Node, no int, text string) {
	p.sources[n] = append(p.sources[n], sourceLine{no, text, len(n.Text)})
}

// Check the physical source, retaining its line numbers. Preserve a source
// newline inside rejected markup: joining the paragraph must not repair it.
func (p *reportParser) checkSource(n *Node, lines []sourceLine) {
	if len(lines) == 0 {
		return
	}
	if len(lines) == 1 {
		p.checkInline(lines[0].number, lines[0].text)
		return
	}
	var src strings.Builder
	for i, l := range lines {
		if i > 0 {
			src.WriteByte('\n')
		}
		src.WriteString(l.text)
	}
	i, start := 0, 0
	var keep []int
	scanInline(src.String(), func(offset int, piece Piece) {
		for i+1 < len(lines) && offset >= start+len(lines[i].text)+1 {
			start += len(lines[i].text) + 1
			i++
		}
		p.diagnose(lines[i].number, piece)
		if piece.Kind == PieceInvalid {
			for j, end := i, i+strings.Count(piece.Text, "\n"); j < end; j++ {
				keep = append(keep, j)
			}
		}
	})
	if len(keep) > 0 {
		var b strings.Builder
		from := 0
		for _, j := range keep {
			at, next := lines[j].end, lines[j+1].end-len(lines[j+1].text)
			b.WriteString(n.Text[from:at])
			b.WriteByte('\n')
			from = next
		}
		b.WriteString(n.Text[from:])
		n.Text = b.String()
	}
}

func (p *reportParser) checkInline(no int, s string) {
	scanInline(s, func(_ int, piece Piece) { p.diagnose(no, piece) })
}

func (p *reportParser) diagnose(no int, piece Piece) {
	switch piece.Kind {
	case PieceInvalid:
		tag := markTag.FindString(piece.Text)
		p.warnings = append(p.warnings, Problem{Line: no, Msg: "warning: " + tag + " is shown as written; use a paired mark around plain text on one line"})
	case PieceLink:
		u := piece.URL
		if id, ok := strings.CutPrefix(u, "#"); ok {
			p.jumps = append(p.jumps, lineJump{no, id})
		} else if Scheme(u) != "" && !Opens(u) {
			p.errShut(no, u)
		} else if Scheme(u) != "" && Unclean(u) {
			p.errUnclean(no, u)
		}
	}
}
