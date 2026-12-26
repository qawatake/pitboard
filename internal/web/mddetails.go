package web

import (
	"regexp"
	"strings"
)

// <details> and <summary>, the only HTML a Markdown file may use: a block
// that opens and closes. The tags written out are always our own: of what
// the file's tag says only "open" is kept, so no other attribute (onclick,
// style) gets through. A tag with no partner stays text.

const tagAttrs = `(?:\s+[a-zA-Z][a-zA-Z0-9_-]*(?:=(?:"[^"]*"|'[^']*'|[^\s"'<>=` + "`" + `]+))?)*\s*>`

var (
	reDetailsAny   = regexp.MustCompile(`(?i)</?details[\s>]`)
	reDetailsTag   = regexp.MustCompile(`^</?(?i:details)[\s>]`)
	reDetailsOpen  = regexp.MustCompile(`^<(?i:details)` + tagAttrs)
	reDetailsClose = regexp.MustCompile(`^</(?i:details)\s*>`)
	reSummaryOpen  = regexp.MustCompile(`^<(?i:summary)` + tagAttrs)
	reSummaryClose = regexp.MustCompile(`^</(?i:summary)\s*>`)
	reAttr         = regexp.MustCompile(`\s([a-zA-Z][a-zA-Z0-9_-]*)(?:=(?:"[^"]*"|'[^']*'|[^\s"'<>=` + "`" + `]+))?`)
)

// tagAt is the length of the tag re finds at the start of s (0: none). A
// tag is short: only linkMax of s is read, so many tags take linear time.
func tagAt(re *regexp.Regexp, s string) int {
	if len(s) < 2 || s[0] != '<' {
		return 0
	}
	return len(re.FindString(s[:min(len(s), linkMax)]))
}

// mdPos is a place in lines: a line, and a byte in it.
type mdPos struct{ line, col int }

// folds is the lines of one level of blocks (a file's, a quote's, a list
// item's) and the <details> tags among them. A tag is read where a block
// may start, a </details> also inside a paragraph.
//
// A line of many tags is read piece by piece, so what is asked of each
// piece must not read the whole line again, nor the lines after it: that is
// read once and kept (paraEnd, bar).
type folds struct {
	src []string
	// lines is src, each line without what was read of it as tags.
	lines []string
	any   bool // there may be a tag that is not text
	// text is the tags that are text, as they have no partner.
	text map[mdPos]bool
	// alone is the tags found to have none while reading with text.
	alone map[mdPos]bool
	open  []openFold
	// paraEnd is where a paragraph ends that is read on from any line
	// before it, back to the one it was looked for from.
	paraEnd int
	// bar is the last | in src[barLine-1] if a table's separator is below
	// it, else -1.
	barLine, bar int
}

type openFold struct {
	mdPos
	deep bool // past maxDepth: text
}

// foldPasses is how often a level is read to find its tags without a
// partner: one that turns into text may change what the lines after it are.
const foldPasses = 4

// summaryMax is how far a <summary>'s end is looked for, so that many
// without one take linear time.
const summaryMax = 4096

// findFolds reads lines, depth deep, for their folds: after it each tag not
// in text has its partner. When the tags do not settle in foldPasses, all
// of them are text.
func findFolds(lines []string, depth int) *folds {
	f := &folds{src: lines, lines: lines}
	for _, l := range lines {
		if reDetailsAny.MatchString(l) {
			f.any = true
			break
		}
	}
	if !f.any {
		return f
	}
	text := map[mdPos]bool{}
	for range foldPasses {
		f = newFolds(lines, text)
		walkBlocks(nil, f, false, depth)
		for _, o := range f.open {
			f.alone[o.mdPos] = true
		}
		if len(f.alone) == 0 {
			return newFolds(lines, text)
		}
		for p := range f.alone {
			text[p] = true
		}
	}
	return &folds{src: lines, lines: lines}
}

func newFolds(lines []string, text map[mdPos]bool) *folds {
	return &folds{src: lines, lines: append([]string(nil), lines...), any: true, text: text, alone: map[mdPos]bool{}}
}

// col is where in line i of src what is left of it starts.
func (f *folds) col(i int) int { return len(f.src[i]) - len(f.lines[i]) }

// at says whether line i starts with a tag that is not text.
func (f *folds) at(i int) bool {
	if !f.any {
		return false
	}
	in := indentOf(f.lines[i])
	t := f.lines[i][in:]
	return in < 4 && (tagAt(reDetailsOpen, t) > 0 || tagAt(reDetailsClose, t) > 0) && !f.text[mdPos{i, f.col(i) + in}]
}

// tag reads the tag line i starts with, a <details> with its <summary>,
// and says at which line to go on; false: there is none. What follows the
// tag on its line is left there as a line of its own.
func (f *folds) tag(b *mdOut, i int) (int, bool) {
	if !f.at(i) {
		return i, false
	}
	line := strings.TrimLeft(f.lines[i], " ")
	at := mdPos{i, len(f.src[i]) - len(line)}
	if n := tagAt(reDetailsClose, line); n > 0 {
		f.lines[i] = strings.TrimLeft(line[n:], " ")
		f.shut(at)
		if b != nil {
			b.WriteString("</details>\n")
		}
		return i, true
	}
	n := tagAt(reDetailsOpen, line)
	f.lines[i] = strings.TrimLeft(line[n:], " ")
	summary, next, ok := f.summary(i)
	// Folds nest no deeper than maxDepth in one level: deeper ones are text.
	f.open = append(f.open, openFold{at, len(f.open) >= maxDepth})
	if b == nil {
		return next, true
	}
	attr := ""
	for _, m := range reAttr.FindAllStringSubmatch(line[:n], -1) {
		if strings.EqualFold(m[1], "open") {
			attr = " open"
		}
	}
	b.WriteString("<details" + attr + ">")
	if ok {
		b.WriteString("<summary>" + inline(strings.TrimSpace(summary)) + "</summary>")
	}
	b.WriteString("\n")
	return next, true
}

// shut closes the innermost open fold with the tag at.
func (f *folds) shut(at mdPos) {
	if len(f.open) == 0 {
		f.alone[at] = true
		return
	}
	o := f.open[len(f.open)-1]
	f.open = f.open[:len(f.open)-1]
	if o.deep {
		f.alone[o.mdPos], f.alone[at] = true, true
	}
}

// summary reads the <summary> that comes next from line i on: its text,
// and the line what follows it is on. It has none if a <details> or
// </details> comes before its end. `code` is told line by line here, so
// that a lone ` in it does not reach past its end.
func (f *folds) summary(i int) (string, int, bool) {
	k := i
	for k < len(f.lines) && blank(f.lines[k]) {
		k++
	}
	if k == len(f.lines) {
		return "", i, false
	}
	l := strings.TrimLeft(f.lines[k], " ")
	n := tagAt(reSummaryOpen, l)
	if n == 0 {
		return "", i, false
	}
	l = l[n:]
	var text []string
	for left := summaryMax; left > 0; l = f.lines[k] {
		end := 0
		_, c, ok := outsideCode([]string{l[:min(len(l), left)]}, func(_, c int, escaped bool) bool {
			end = tagAt(reSummaryClose, l[c:])
			return end > 0 || !escaped && tagAt(reDetailsTag, l[c:]) > 0
		})
		if ok {
			if end == 0 {
				break
			}
			f.lines[k] = strings.TrimLeft(l[c+end:], " ")
			return strings.Join(trimEach(append(text, l[:c])), "\n"), k, true
		}
		text = append(text, l)
		left -= len(l) + 1
		if k++; k == len(f.lines) {
			break
		}
	}
	return "", i, false
}

// paragraph reads the paragraph line i starts, up to a line that starts
// another block or to a </details> in it that closes a fold: its lines, and
// the line to go on at.
func (f *folds) paragraph(i int) ([]string, int) {
	if i >= f.paraEnd {
		f.paraEnd = i + 1
		for e := i + 1; e < len(f.lines) && !blank(f.lines[e]) && !startsBlock(f.lines[e]) && !f.at(e); e++ {
			f.paraEnd = e + 1
		}
	}
	p := f.lines[i:f.paraEnd]
	if len(f.open) == 0 {
		return p, f.paraEnd
	}
	l, c, ok := outsideCode(p, func(l, c int, escaped bool) bool {
		return !escaped && tagAt(reDetailsClose, p[l][c:]) > 0 && !f.text[mdPos{i + l, f.col(i+l) + c}]
	})
	if !ok {
		return p, f.paraEnd
	}
	cut := p[l]
	p = append(append([]string(nil), p[:l]...), cut[:c])
	f.lines[i+l] = cut[c:]
	return p, i + l
}

// table says whether line i is the head of a table.
func (f *folds) table(i int) bool {
	if f.barLine != i+1 {
		f.barLine, f.bar = i+1, -1
		if i+1 < len(f.lines) {
			if k := strings.LastIndexByte(f.src[i], '|'); k >= 0 && reTableSep.MatchString(f.lines[i+1]) && strings.Contains(f.lines[i+1], "-") {
				f.bar = k
			}
		}
	}
	return f.bar >= f.col(i)
}

// outsideCode finds the first < in lines, not in `code`, that is says yes
// to (escaped: it comes after a \).
func outsideCode(lines []string, is func(l, c int, escaped bool) bool) (l, c int, ok bool) {
	for ; l < len(lines); l, c = l+1, 0 {
		for c < len(lines[l]) {
			s := lines[l][c:]
			switch {
			case s[0] == '<' && is(l, c, false):
				return l, c, true
			case s[0] == '\\' && len(s) > 1:
				if s[1] == '<' && is(l, c+1, true) {
					return l, c + 1, true
				}
				c += 2
			case s[0] == '`':
				n := len(s) - len(strings.TrimLeft(s, "`"))
				l, c = codeEnd(lines, l, c+n, s[:n])
			default:
				c++
			}
		}
	}
	return 0, 0, false
}

// codeEnd is the place after the next ticks from line l, byte c on, or that
// place itself if there are none: as inlineAt reads `code`.
func codeEnd(lines []string, l, c int, ticks string) (int, int) {
	from := c
	for k := l; k < len(lines); k, from = k+1, 0 {
		if n := strings.Index(lines[k][from:], ticks); n >= 0 {
			return k, from + n + len(ticks)
		}
	}
	return l, c
}
