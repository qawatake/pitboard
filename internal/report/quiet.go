package report

import (
	"fmt"
	"strings"
)

// quiet="y" on a Section or a Fold says the person need not read what is
// in it (a record, a routine job): nothing in it, however deep, may ask
// for them. check refuses the marks (look="y", <Look>), an Ask and
// wait="you" there; the row commands put no mark of their own there, and
// take the marks the person has read off what they move in.

// inQuiet says whether n is a quiet="y" part or in one.
func inQuiet(n *Node) bool {
	for u := n; u != nil; u = u.Up {
		if u.Quiet {
			return true
		}
	}
	return false
}

// checkQuiet says what asks for the person inside a quiet="y" part.
func (p *reportParser) checkQuiet(nodes []*Node) {
	const why = `inside quiet="y" (what the person need not read)`
	WalkAll(nodes, func(n *Node) {
		if !inQuiet(n) {
			return
		}
		switch {
		case n.Kind == KindQuestion:
			p.errf(n.line, `%s can't be %s: move it out`, n.label(), why)
			return
		case n.Look != "" && n.Quiet:
			p.errf(n.line, `%s can't have both quiet="y" and look="y": take one off`, n.label())
		case n.Look != "":
			p.errf(n.line, `%s has look="y" %s: take look="y" off, or move the row out`, n.label(), why)
		}
		if n.Wait != "" {
			p.errf(n.line, `%s has wait="you" %s: take wait="you" off, or move the row out`, n.label(), why)
		}
	})
	for _, l := range Looks(nodes) {
		if inQuiet(l.Lines[0]) {
			p.errf(l.StartLine, `<Look> can't be %s: take its tags off, or move the lines out`, why)
		}
	}
}

// label is n's opening tag with what tells it from others, for messages.
func (n *Node) label() string {
	if n.ID != "" {
		return fmt.Sprintf(`<%s id="%s">`, tagName(n), n.ID)
	}
	if n.Kind == KindDetails {
		return fmt.Sprintf(`<Fold title="%s">`, attrValue(n.Text))
	}
	return "<" + tagName(n) + ">"
}

// quietAt says whether a line inserted before the line index at would be
// in a quiet="y" part.
func (d *doc) quietAt(at int) bool {
	in := false
	WalkAll(d.nodes, func(n *Node) {
		in = in || (n.Quiet && n.line <= at && (n.end == 0 || at < n.end))
	})
	return in
}

// mark is a look="y" row, or a <Look>.
type mark struct {
	row  *Node // nil for a Look
	look *Look
}

// marksIn is the marks on n and in it, in the order of the report. What a
// quiet="y" Fold in it holds is left out (check refuses marks there), and
// so is an Ask's look="y", which marks nothing.
func marksIn(n *Node) []mark {
	var out []mark
	seen := map[*Look]bool{}
	var rec func(n *Node)
	rec = func(n *Node) {
		if n.Quiet {
			return
		}
		if n.Look != "" && n.Kind != KindQuestion {
			out = append(out, mark{row: n})
		}
		if l := n.Wrap; l != nil && !seen[l] {
			seen[l] = true
			out = append(out, mark{look: l})
		}
		for _, ns := range [][]*Node{n.Kids, n.Body, n.Subs} {
			for _, k := range ns {
				rec(k)
			}
		}
	}
	rec(n)
	return out
}

// unmark takes the marks off the row (or Section or Fold) id and what it
// holds, before it becomes quiet. unread is those of them the person has
// not read, as unreadIn words them. A part that is quiet already is left
// alone: marks in it are the AI's to fix.
func unmark(src, id string, unreadIn func([]*Node) map[*Node]string) (out string, unread []string, err error) {
	d, err := load(src)
	if err != nil {
		return "", nil, err
	}
	n, err := d.target(id)
	if err != nil {
		return "", nil, err
	}
	if inQuiet(n) {
		return src, nil, nil
	}
	marks := marksIn(n)
	if len(marks) == 0 {
		return src, nil, nil
	}
	var words map[*Node]string
	if unreadIn != nil {
		words = unreadIn(d.nodes)
	}
	looks := 0
	for _, m := range marks {
		lines := []*Node{m.row}
		if m.look != nil {
			lines = m.look.Lines
			looks++
		} else if t, ok := splitTag(d.lines[m.row.line-1]); ok {
			t.set("look", "")
			d.lines[m.row.line-1] = t.String()
		}
		for _, l := range lines {
			if w, ok := words[l]; ok {
				unread = append(unread, w)
				break
			}
		}
	}
	out = d.src()
	for range looks {
		if d, err = load(out); err != nil {
			return "", nil, err
		}
		if n, err = d.target(id); err != nil {
			return "", nil, err
		}
		for _, m := range marksIn(n) {
			if m.look != nil {
				if out, err = d.dropLook(m.look); err != nil {
					if len(unread) > 0 { // that refuses the edit first
						err = &EditError{Unread: unread}
					}
					return "", nil, err
				}
				break
			}
		}
	}
	return out, unread, nil
}

// dropLook is the report without the tags of l, its lines reading as they
// did. The tags did two things their lines now do without: they ended a
// paragraph (a blank line does, put in only where two would join), and
// lines written deeper than the tag read as at its depth (they are moved
// there). The parser is the judge: the first way that reads the same is
// taken.
func (d *doc) dropLook(l *Look) (string, error) {
	fail := fmt.Errorf("not written: line %d: this <Look> cannot come off without changing how its lines read; take its tags off by hand first", l.StartLine)
	if l.EndLine == 0 {
		return "", fail
	}
	start, end := l.StartLine-1, l.EndLine-1
	// A closing tag after a mark written across lines is on a later line.
	for end < len(d.lines) && !strings.HasSuffix(strings.TrimSpace(d.lines[end]), "</Look>") {
		end++
	}
	if end == len(d.lines) {
		return "", fail
	}
	t, ok := splitTag(d.lines[start])
	if !ok {
		return "", fail
	}
	inner := append([]string(nil), d.lines[start+1:end+1]...)
	if start == end {
		t.rest = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(t.rest), "</Look>"))
	} else {
		last := len(inner) - 1
		inner[last] = strings.TrimRight(strings.TrimSuffix(strings.TrimRight(inner[last], " \t"), "</Look>"), " \t")
		if inner[last] == "" {
			inner = inner[:last]
		}
	}
	first := strings.TrimSpace(t.rest)
	inner = undent(inner, len(t.indent), first != "")
	if first != "" {
		// Its end stays: two spaces there break the line.
		inner = append([]string{t.indent + strings.TrimLeft(t.rest, " \t")}, inner...)
	}

	want := reading(d.nodes, l)
	for _, trim := range []bool{false, true} {
		for _, blanks := range [][2]bool{{false, false}, {true, false}, {false, true}, {true, true}} {
			before := append([]string(nil), d.lines[:start]...)
			body := append([]string(nil), inner...)
			if trim {
				// A line break at a tag broke nothing.
				trimBreak(before)
				trimBreak(body)
			}
			if blanks[0] {
				before = append(before, "")
			}
			if blanks[1] {
				body = append(body, "")
			}
			out := strings.Join(append(append(before, body...), d.lines[end+1:]...), "\n")
			nodes, probs, err := Parse(out)
			if err != nil {
				return "", err
			}
			if len(probs) <= len(d.probs) && reading(nodes, nil) == want {
				return out, nil
			}
		}
	}
	return "", fail
}

// trimBreak takes a line break off the end of the last of lines.
func trimBreak(lines []string) {
	if k := len(lines) - 1; k >= 0 {
		lines[k] = strings.TrimRight(strings.TrimSuffix(strings.TrimRight(lines[k], " \t"), "\\"), " \t")
	}
}

// undent moves the lines inside a <Look> written at depth to where they
// read: as much to the left as the first line of text is deeper than the
// tag (nothing when text is on the tag's line). A Code moves whole, so
// what it holds stays as it is.
func undent(lines []string, depth int, onTag bool) []string {
	const none = -1
	by, code := none, none // code: how far the Code being read moves
	if onTag {
		by = 0
	}
	isCode := func(l string) bool {
		t, ok := splitTag(l)
		return ok && t.name == "Code"
	}
	inCode := false
	for _, l := range lines {
		if by != none {
			break
		}
		switch {
		case inCode:
			inCode = strings.TrimSpace(l) != "</Code>"
		case isCode(l):
			inCode = !strings.HasSuffix(strings.TrimSpace(l), "</Code>")
		case !blank(l):
			by = max(len(leading(l))-depth, 0)
		}
	}
	if by == none { // only Code: its own depth
		by = 0
		for _, l := range lines {
			if !blank(l) {
				by = max(len(leading(l))-depth, 0)
				break
			}
		}
	}
	out := make([]string, len(lines))
	for i, l := range lines {
		in := len(leading(l))
		switch {
		case code != none:
			out[i] = dedent(l, code)
			if strings.TrimSpace(l) == "</Code>" {
				code = none
			}
		case isCode(l):
			code = min(by, in)
			out[i] = dedent(l, code)
			if strings.HasSuffix(strings.TrimSpace(l), "</Code>") {
				code = none
			}
		case blank(l):
			out[i] = l
		default:
			out[i] = dedent(l, in-max(in-by, min(in, depth)))
		}
	}
	return out
}

// reading is how nodes read: every line, what it says, its place and the
// <Look> it is in, without where it is written. The Look skip counts as
// none.
func reading(nodes []*Node, skip *Look) string {
	var b strings.Builder
	looks := map[*Look]int{}
	var rec func(ns []*Node)
	rec = func(ns []*Node) {
		b.WriteString("(")
		for _, n := range ns {
			look := 0
			if l := n.Wrap; l != nil && l != skip {
				if looks[l] == 0 {
					looks[l] = len(looks) + 1
				}
				look = looks[l]
			}
			fmt.Fprintf(&b, "%d %q %q %q %d %v %q %d", n.Kind, n.Key, n.Text, n.Num, n.Level, n.Head, n.Code, look)
			rec(n.Kids)
			rec(n.Body)
			rec(n.Subs)
		}
		b.WriteString(")")
	}
	rec(nodes)
	return b.String()
}
