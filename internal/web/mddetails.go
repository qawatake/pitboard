package web

import (
	"html"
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
	reDetailsOpen  = regexp.MustCompile(`^<(?i:details)` + tagAttrs)
	reDetailsClose = regexp.MustCompile(`^</(?i:details)\s*>`)
	reSummaryOpen  = regexp.MustCompile(`^<(?i:summary)` + tagAttrs)
	// reSummaryEnd is a summary's end, or a tag that shows it has none.
	reSummaryEnd = regexp.MustCompile(`(?i)</summary\s*>|</?details[\s>]`)
	reAttr       = regexp.MustCompile(`\s([a-zA-Z][a-zA-Z0-9_-]*)(?:=(?:"[^"]*"|'[^']*'|[^\s"'<>=` + "`" + `]+))?`)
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
type folds struct {
	src []string
	// lines is src, each line without what was read of it as tags.
	lines []string
	// text is the tags that are text, as they have no partner.
	text map[mdPos]bool
	// alone is the tags found to have none while reading with text.
	alone map[mdPos]bool
	open  []openFold
	any   bool // there may be a tag at all
}

type openFold struct {
	mdPos
	deep bool // past maxDepth: text
}

// foldPasses is how often a level is read to find its tags without a
// partner: one that turns into text may change what the lines after it are.
const foldPasses = 3

// findFolds reads lines, depth deep, for their folds.
func findFolds(lines []string, depth int) *folds {
	f := &folds{src: lines, lines: lines, text: map[mdPos]bool{}}
	for _, l := range lines {
		if reDetailsAny.MatchString(l) {
			f.any = true
			break
		}
	}
	if !f.any {
		return f
	}
	for n := 1; ; n++ {
		f.rewind()
		f.alone = map[mdPos]bool{}
		walkBlocks(nil, f, false, depth)
		for _, o := range f.open {
			f.alone[o.mdPos] = true
		}
		if len(f.alone) == 0 || n == foldPasses {
			break
		}
		for p := range f.alone {
			f.text[p] = true
		}
	}
	f.rewind()
	return f
}

func (f *folds) rewind() {
	f.lines = append(f.lines[:0:0], f.src...)
	f.open = nil
}

// pos is the place of what is left of line i, after its indent.
func (f *folds) pos(i int) mdPos {
	return mdPos{i, len(f.src[i]) - len(f.lines[i]) + indentOf(f.lines[i])}
}

// at says whether line i starts with a tag that is not text.
func (f *folds) at(i int) bool {
	if !f.any || indentOf(f.lines[i]) >= 4 {
		return false
	}
	t := strings.TrimLeft(f.lines[i], " ")
	return (tagAt(reDetailsOpen, t) > 0 || tagAt(reDetailsClose, t) > 0) && !f.text[f.pos(i)]
}

// tag reads the tag line i starts with, a <details> with its <summary>,
// and says at which line to go on; false: there is none. What follows the
// tag on its line is left there as a line of its own.
func (f *folds) tag(b *mdOut, i int) (int, bool) {
	if !f.at(i) {
		return i, false
	}
	at := f.pos(i)
	line := strings.TrimLeft(f.lines[i], " ")
	if n := tagAt(reDetailsClose, line); n > 0 {
		f.lines[i] = strings.TrimLeft(line[n:], " ")
		f.shut(b, at, line[:n])
		return i, true
	}
	n := tagAt(reDetailsOpen, line)
	tag := line[:n]
	f.lines[i] = strings.TrimLeft(line[n:], " ")
	summary, next, ok := f.summary(i)
	// Folds nest no deeper than maxDepth in one level: deeper ones are text.
	f.open = append(f.open, openFold{at, len(f.open) >= maxDepth})
	if b == nil {
		return next, true
	}
	if f.alone[at] {
		f.open = f.open[:len(f.open)-1]
		if ok {
			tag += "<summary>" + summary + "</summary>"
		}
		b.WriteString("<p>" + html.EscapeString(tag) + "</p>\n")
		return next, true
	}
	attr := ""
	for _, m := range reAttr.FindAllStringSubmatch(tag, -1) {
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
func (f *folds) shut(b *mdOut, at mdPos, tag string) {
	if b != nil {
		if f.alone[at] || len(f.open) == 0 {
			b.WriteString("<p>" + html.EscapeString(tag) + "</p>\n")
			return
		}
		f.open = f.open[:len(f.open)-1]
		b.WriteString("</details>\n")
		return
	}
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
// and the line what follows it is on. Its search ends at the next
// <details> or </details>, so many of them take linear time.
func (f *folds) summary(i int) (string, int, bool) {
	k := i
	for k < len(f.lines) && blank(f.lines[k]) {
		k++
	}
	if k == len(f.lines) {
		return "", i, false
	}
	first := strings.TrimLeft(f.lines[k], " ")
	n := tagAt(reSummaryOpen, first)
	if n == 0 {
		return "", i, false
	}
	var text []string
	for l := first[n:]; ; l = f.lines[k] {
		if m := reSummaryEnd.FindStringIndex(l); m != nil {
			if !strings.EqualFold(l[m[0]:min(len(l), m[0]+3)], "</s") {
				return "", i, false
			}
			text = append(text, l[:m[0]])
			f.lines[k] = strings.TrimLeft(l[m[1]:], " ")
			return strings.Join(trimEach(text), "\n"), k, true
		}
		text = append(text, l)
		if k++; k == len(f.lines) {
			return "", i, false
		}
	}
}

// cutAtClose finds the first </details> in line i of a paragraph that
// closes a fold (not in `code`, not after a \): it gives the text before
// it, and leaves the line from the tag on.
func (f *folds) cutAtClose(i int) (string, bool) {
	line := f.lines[i]
	if len(f.open) == 0 || !reDetailsAny.MatchString(line) {
		return "", false
	}
	start := len(f.src[i]) - len(line)
	noTicks := map[int]bool{} // as in inlineAt
	for k := 0; k < len(line); k++ {
		switch line[k] {
		case '\\':
			k++
		case '`':
			n := 1
			for k+n < len(line) && line[k+n] == '`' {
				n++
			}
			end := -1
			if !noTicks[n] {
				if end = strings.Index(line[k+n:], line[k:k+n]); end < 0 {
					noTicks[n] = true
				}
			}
			if end >= 0 {
				k += n + end
			}
			k += n - 1
		case '<':
			if tagAt(reDetailsClose, line[k:]) > 0 && !f.text[mdPos{i, start + k}] {
				f.lines[i] = line[k:]
				return line[:k], true
			}
		}
	}
	return "", false
}
