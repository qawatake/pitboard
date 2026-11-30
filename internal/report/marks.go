package report

import (
	"regexp"
	"strings"
)

// Names in lowercase belong to the inline grammar. The part parser takes
// its own names (including case errors) before handing text to this one.
const markTagPattern = `</?[a-z][a-z0-9-]*(?:[ \t]+[^<>\n]*)?/?>`

// ContainsMarkTag reports whether a text contains a lowercase tag of the inline grammar.
func ContainsMarkTag(s string) bool { return nextMarkTag(s) != nil }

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
		m := nextMarkTag(s[pos:])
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
	line, _, _ := strings.Cut(s, "\n")
	return Piece{Kind: pieceUnclosed, Text: line}, len(line)
}

// A tag in a Markdown leaf can close beyond the leaf. Keep the whole
// overlap literal so links following its ** or ](url) do not get a digit.
func overlappingMark(s string, labelStart int, label string, end int) (PieceKind, int) {
	kind := PiecePlain
	for pos := 0; pos < len(label); {
		tag := nextMarkTag(label[pos:])
		if tag == nil {
			break
		}
		at := labelStart + pos + tag[0]
		piece, size := readMark(s[at:], tag[1]-tag[0])
		end = max(end, at+size)
		kind = PieceInvalid
		if piece.Kind == pieceUnclosed {
			return pieceUnclosed, end
		}
		pos += tag[0] + size
	}
	return kind, end
}

// InlineText removes the structural ** of a small heading containing marks.
// The heading itself supplies its style. Ordinary inline bold stays a leaf.
func (n *Node) InlineText() string {
	if n.Head && reSubHead.MatchString(n.Text) && ContainsMarkTag(n.Text) {
		return n.Text[2 : len(n.Text)-2]
	}
	return n.Text
}

type sourceLine struct {
	number int
	text   string
}

// Mark pairs crossing physical lines are invalid. Read their whole source as
// one literal before blank lines or list markers can turn its middle into
// independent blocks (and accidentally make a link inside it actionable).
// Real part boundaries still end text, and Code is opaque.
func markLines(lines []string) []sourceLine {
	ends := map[int]int{}
	var stack []int
	code := false
	for i, raw := range lines {
		s := strings.TrimSpace(raw)
		if code {
			if s == "</Code>" {
				code = false
			}
			continue
		}
		if name := reTagName.FindStringSubmatch(s); name != nil && (canonicalPart(name[1]) != "" || name[1][0] >= 'A' && name[1][0] <= 'Z') {
			stack = nil
			if strings.HasPrefix(s, "</") {
				continue
			}
			m := reOpen.FindStringSubmatch(s)
			if m == nil {
				continue
			}
			if m[1] == "Code" {
				code = strings.TrimSpace(m[3]) != "</Code>"
				continue
			}
			s = m[3]
		}
		tail := reTail.FindStringSubmatch(s)
		partEnds := tail != nil && (canonicalPart(tail[2]) != "" || tail[2][0] >= 'A' && tail[2][0] <= 'Z')
		if partEnds {
			s = tail[1]
		}
		for {
			m := nextMarkTag(s)
			if m == nil {
				break
			}
			token := s[m[0]:m[1]]
			s = s[m[1]:]
			switch {
			case strings.HasSuffix(token, "/>"):
			case !strings.HasPrefix(token, "</"):
				stack = append(stack, i)
			case len(stack) > 0:
				start := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				if start != i {
					ends[start] = i
				}
			}
		}
		if partEnds {
			stack = nil
		}
	}
	out := make([]sourceLine, 0, len(lines))
	for i := 0; i < len(lines); i++ {
		line := sourceLine{i + 1, lines[i]}
		if end := ends[i]; end > i {
			var b strings.Builder
			b.WriteString(line.text)
			for i < end {
				i++
				end = max(end, ends[i])
				b.WriteByte('\n')
				b.WriteString(lines[i])
			}
			line.text = b.String()
		}
		out = append(out, line)
	}
	return out
}

var sourceMarkToken = regexp.MustCompile("`[^`]+`|" + markTagPattern)

// nextMarkTag finds the next inline tag outside a backtick code span.
// All boundary scans use it, including lookahead across physical lines.
func nextMarkTag(s string) []int {
	for pos := 0; pos < len(s); {
		m := sourceMarkToken.FindStringIndex(s[pos:])
		if m == nil {
			return nil
		}
		m[0] += pos
		m[1] += pos
		if s[m[0]] == '<' {
			return m
		}
		pos = m[1]
	}
	return nil
}

func (p *reportParser) checkInline(no int, s string) (unclosed bool) {
	last := 0
	scanInline(s, func(offset int, piece Piece) {
		no += strings.Count(s[last:offset], "\n")
		last = offset
		p.diagnose(no, piece)
		unclosed = piece.Kind == pieceUnclosed
	})
	return unclosed
}

func (p *reportParser) diagnose(no int, piece Piece) {
	switch piece.Kind {
	case PieceInvalid, pieceUnclosed:
		tag := piece.Text
		if m := nextMarkTag(tag); m != nil {
			tag = tag[m[0]:m[1]]
		}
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
