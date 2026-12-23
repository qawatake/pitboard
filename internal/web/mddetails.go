package web

import (
	"regexp"
	"strings"
)

// <details> and <summary>, the only HTML a Markdown file may use: a block
// that opens and closes. The tags written out are always our own: of what
// the file's tag says only "open" is kept, so no other attribute (onclick,
// style) gets through. A <details> with no </details> stays text.

const tagAttrs = `(?:\s+[a-zA-Z][a-zA-Z0-9_-]*(?:=(?:"[^"]*"|'[^']*'|[^\s"'<>=` + "`" + `]+))?)*\s*>`

var (
	reDetailsOpen  = regexp.MustCompile(`^<(?i:details)` + tagAttrs)
	reDetailsClose = regexp.MustCompile(`^</(?i:details)\s*>`)
	reSummaryOpen  = regexp.MustCompile(`^<(?i:summary)` + tagAttrs)
	reSummaryClose = regexp.MustCompile(`</(?i:summary)\s*>`)
	reAttr         = regexp.MustCompile(`\s([a-zA-Z][a-zA-Z0-9_-]*)(?:=(?:"[^"]*"|'[^']*'|[^\s"'<>=` + "`" + `]+))?`)
	// reContainers is the marks of the quotes and lists a line is in.
	reContainers = regexp.MustCompile(`^(?: *(?:>|[-*+] |\d{1,9}[.)] ))* *`)
)

// closeMax is the longest </details> looked for at the end of a line.
const closeMax = 32

// mdPos is a place in lines: a line, and a byte in it.
type mdPos struct{ line, col int }

// mdSpan is a closing tag: where it starts, and where it ends in its line.
type mdSpan struct {
	mdPos
	end int
}

// tagAt is the length of the tag re finds at the start of s (0: none). A
// tag is short: only linkMax of s is read, so many tags take linear time.
func tagAt(re *regexp.Regexp, s string) int {
	if len(s) < 2 || s[0] != '<' {
		return 0
	}
	return len(re.FindString(s[:min(len(s), linkMax)]))
}

// opensDetails says whether line starts with a <details> tag.
func opensDetails(line string) bool {
	return indentOf(line) < 4 && tagAt(reDetailsOpen, line[indentOf(line):]) > 0
}

// detailsPairs finds the </details> of each <details> in lines, in one
// pass. A <details> counts at the start of a line (or right after another
// such tag), a </details> at the start or the end of one, both also in a
// quote or a list; neither counts in a fenced code block.
func detailsPairs(lines []string) map[mdPos]mdSpan {
	var open []mdPos
	pairs := map[mdPos]mdSpan{}
	shut := func(line, col, end int) {
		if n := len(open); n > 0 {
			pairs[open[n-1]] = mdSpan{mdPos{line, col}, end}
			open = open[:n-1]
		}
	}
	fence := ""
	for i, l := range lines {
		if fence != "" {
			t := strings.TrimLeft(l, " >")
			if strings.HasPrefix(t, fence) && strings.Trim(t, fence[:1]+" ") == "" {
				fence = ""
			}
			continue
		}
		if !strings.ContainsAny(l, "<`~") {
			continue
		}
		at := len(reContainers.FindString(l))
		if m := fenceOpen(l[at:]); m != nil {
			fence = m[2]
			continue
		}
		for at < len(l) {
			if n := tagAt(reDetailsOpen, l[at:]); n > 0 {
				open = append(open, mdPos{i, at})
				at += n
			} else if n := tagAt(reDetailsClose, l[at:]); n > 0 {
				shut(i, at, at+n)
				at += n
			} else {
				break
			}
			at += indentOf(l[at:])
		}
		// The closing tags the rest of the line ends with, the first first.
		var ends []mdSpan
		for stop := len(l); stop > at; {
			// Only the last tag's worth of the line is read each time.
			t := strings.TrimRight(l[at:stop], " ")
			from := strings.LastIndexByte(t[max(0, len(t)-closeMax):], '<')
			if from < 0 {
				break
			}
			from += max(0, len(t)-closeMax)
			if n := tagAt(reDetailsClose, t[from:]); n == 0 || from+n != len(t) {
				break
			}
			ends = append(ends, mdSpan{mdPos{i, at + from}, at + len(t)})
			stop = at + from
		}
		for k := len(ends) - 1; k >= 0; k-- {
			shut(i, ends[k].col, ends[k].end)
		}
	}
	return pairs
}

// renderDetails renders the <details> at the start of lines[i], closed at
// pairs, and says at which line what follows it starts.
func renderDetails(b *mdOut, lines []string, i int, pairs map[mdPos]mdSpan, depth int) int {
	at := mdPos{i, indentOf(lines[i])}
	for {
		end := pairs[at]
		first := lines[at.line]
		n := tagAt(reDetailsOpen, first[at.col:])
		attr := ""
		for _, m := range reAttr.FindAllStringSubmatch(first[at.col:at.col+n], -1) {
			if strings.EqualFold(m[1], "open") {
				attr = " open"
			}
		}
		var body []string
		if at.line == end.line {
			body = []string{first[at.col+n : end.col]}
		} else {
			body = append(body, first[at.col+n:])
			body = append(body, lines[at.line+1:end.line]...)
			body = append(body, lines[end.line][:end.col])
		}
		b.WriteString("<details" + attr + ">")
		body = renderSummary(b, body)
		b.WriteString("\n")
		renderBlocks(b, body, false, depth+1)
		b.WriteString("</details>\n")

		// What follows on the line of the closing tag.
		rest := lines[end.line][end.end:]
		next := mdPos{end.line, end.end + indentOf(rest)}
		if _, ok := pairs[next]; ok {
			at = next
			continue
		}
		if !blank(rest) {
			renderBlocks(b, []string{strings.TrimLeft(rest, " ")}, false, depth+1)
		}
		return end.line + 1
	}
}

// renderSummary renders the <summary> body starts with, if any, and gives
// what is left of body.
func renderSummary(b *mdOut, body []string) []string {
	i := 0
	for i < len(body) && blank(body[i]) {
		i++
	}
	if i == len(body) {
		return nil
	}
	first := strings.TrimLeft(body[i], " ")
	n := tagAt(reSummaryOpen, first)
	if n == 0 {
		// The text beside the tag is not indented by the space between them.
		if i == 0 {
			body = append([]string{first}, body[1:]...)
		}
		return body
	}
	var text []string
	for l := first[n:]; ; l = body[i] {
		if m := reSummaryClose.FindStringIndex(l); m != nil {
			text = append(text, l[:m[0]])
			b.WriteString("<summary>" + inline(strings.TrimSpace(strings.Join(trimEach(text), "\n"))) + "</summary>")
			return append([]string{strings.TrimLeft(l[m[1]:], " ")}, body[i+1:]...)
		}
		text = append(text, l)
		if i++; i == len(body) {
			return body // no </summary>: it stays text
		}
	}
}
