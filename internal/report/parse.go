package report

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

// The report is written with named parts:
//
//	<Section title="...">
//	  <Item id="hook" state="doing" status="作業中">title
//	    contents
//	  </Item>
//	</Section>
//
// A line whose text starts with "<" and a capital letter opens a part and
// "</Name>" closes it; every other line is text (inline Markdown). Anything
// unknown or misplaced is a Problem: `pitboard check` prints them, and the
// viewer shows them above what it could read.

// Problem is one thing wrong with the report, at a 1-based line.
type Problem struct {
	Line int
	Msg  string
	// lost: something written could not be shown as written (a line
	// dropped, a part not read as a part).
	lost bool
}

func (p Problem) String() string { return fmt.Sprintf("%d: %s", p.Line, p.Msg) }

type partSpec struct {
	attrs    map[string]bool // attribute -> required
	parents  []string        // where it may appear ("" is the top level)
	oneLine  bool            // its content is a single line of text
	holdsAny bool            // holds parts and text (Section, Fold)
}

var parts = map[string]partSpec{
	"Title":   {attrs: map[string]bool{}, parents: []string{""}, oneLine: true},
	"Section": {attrs: map[string]bool{"title": true, "quiet": false}, parents: []string{""}, holdsAny: true},
	"Item":    {attrs: map[string]bool{"id": true, "state": false, "status": false, "note": false, "ask": false, "wait": false, "look": false}, parents: []string{"", "Section", "Fold"}},
	"Ask":     {attrs: map[string]bool{"id": true, "look": false}, parents: []string{"", "Section", "Fold"}},
	"Option":  {attrs: map[string]bool{"key": true}, parents: []string{"Ask"}, oneLine: true},
	"Door":    {attrs: map[string]bool{"id": true, "path": false, "url": false, "ask": false, "look": false}, parents: []string{"", "Section", "Fold"}, oneLine: true},
	"Fold":    {attrs: map[string]bool{"title": true, "id": false, "look": false, "quiet": false}, parents: []string{"", "Section", "Fold"}, holdsAny: true},
	"Notice":  {attrs: map[string]bool{"id": true, "at": false}, parents: []string{""}},
	"Code":    {attrs: map[string]bool{"lang": false}, parents: []string{"", "Section", "Fold", "Item", "Notice"}},
	// Look wraps lines of text: it is no part of its own (its lines are
	// the part's around it), only what they are marked with.
	"Look": {attrs: map[string]bool{}, parents: []string{"", "Section", "Fold", "Item"}},
}

// AtLayout is how a Notice's at is written: local time to the minute.
const AtLayout = "2006-01-02 15:04"

// partNames is every part, in the order the format introduces them, for
// messages (TestPartNamesListEveryPart keeps it in step with parts).
var partNames = []string{"Title", "Section", "Item", "Ask", "Option", "Door", "Fold", "Notice", "Code", "Look"}

var (
	reOpen      = regexp.MustCompile(`(?s)^<([A-Z][A-Za-z0-9]*)((?:\s+[A-Za-z_][A-Za-z0-9_-]*="[^"]*")*)\s*>(.*)$`)
	reOpenAny   = regexp.MustCompile(`^<([A-Z][A-Za-z0-9]*)`)
	reAttr      = regexp.MustCompile(`([A-Za-z_][A-Za-z0-9_-]*)="([^"]*)"`)
	reClose     = regexp.MustCompile(`^</([A-Za-z][A-Za-z0-9]*)>\s*(.*)$`)
	reTail      = regexp.MustCompile(`(?s)^(.*?)</([A-Za-z][A-Za-z0-9]*)>\s*$`)
	inlineClose = regexp.MustCompile(`^</[a-z][a-z0-9-]*>`)
	reIDForm    = regexp.MustCompile(`^[a-z0-9-]{1,16}$`)
	reKeyForm   = regexp.MustCompile(`^[a-z]$`)
	reTagName   = regexp.MustCompile(`^</?([A-Za-z][A-Za-z0-9_-]*)`)
	reNumbered  = regexp.MustCompile(`(?s)^([0-9]{1,3}\.)[ \t]+(.*)$`)
	reSubHead   = regexp.MustCompile(`^\*\*[^*]+\*\*$`)
	reHeadWord  = regexp.MustCompile(`^\*\*[^*]+\*\*[:：]`)
)

// maxNotices is how many Notice parts a report may have.
const maxNotices = 3

// maxListLevel is how deep lists nest (levels 0, 1, 2).
const maxListLevel = 2

// ViewerKeys are the keys the viewer uses for itself; an Option cannot use
// them as its key.
const ViewerKeys = "cgjklmqrsuxy"

// ViewerKeyList is ViewerKeys spaced out for messages ("c j k ...").
func ViewerKeyList() string { return strings.Join(strings.Split(ViewerKeys, ""), " ") }

type frame struct {
	name   string // "" for the top level
	n      *Node  // nil for an unknown part (its contents go to the parent)
	line   int
	titled bool  // Item / Ask: the first text line (the title) has been read
	para   *Node // paragraph being read
	indent int   // Code: indentation of the opening tag, removed from its lines
	keys   map[string]bool
	// The text in the part: base is the indentation of its first text line
	// (-1 until there is one), list the list lines open at each level, brk
	// that the last line ended with a line break, gap that a blank line came
	// last.
	base int
	list []*Node
	cols []int // where each open list line's mark was written (rel)
	brk  bool
	gap  bool
	// A <Look> (n is nil: its lines go in the part around it): look is
	// what they are marked with (nil when the Look is misplaced: its
	// lines are read, not marked), shift how much deeper than the tag its
	// first text line is written (-1 until there is one), taken off its
	// lines, so the lines read the same indented under the tag or not.
	look  *Look
	shift int
	// held: a part was opened inside the Look (an error said once: the
	// Look is not empty for want of text).
	held bool
	// stray: a Look opened by a tag inside a line (an error said there):
	// it is followed to its </Look>, but not said again if never closed.
	stray bool
}

type reportParser struct {
	// indent is the indentation of the line being read (-1: text on the
	// line of a tag), brk whether it ends with a line break (two spaces or
	// a backslash).
	indent  int
	brk     bool
	root    frame
	stack   []*frame
	probs   []Problem
	ids     map[string]int
	notices int // how many Notice parts so far
	nodes   []*Node
	// jumps is every jump ([text](#id)) read, with its line: checked
	// against the ids once the whole report is read.
	jumps    []lineJump
	warnings []Problem
	// last is the physical line the line being read ends on (a mark
	// across lines is read as one line).
	last int
}

type lineJump struct {
	line   int
	target string
}

func (p *reportParser) errf(line int, format string, args ...any) {
	p.probs = append(p.probs, Problem{Line: line, Msg: fmt.Sprintf(format, args...)})
}

// errShut is the error for a link to url, whose scheme cannot be opened
// (Opens).
func (p *reportParser) errShut(line int, url string) {
	p.errf(line, "url %q: scheme %q can't be opened (use http(s) or an app's own scheme)", url, Scheme(url))
}

// errUnclean is errf for a URL with a space or a control character
// (Unclean).
func (p *reportParser) errUnclean(line int, url string) {
	p.errf(line, "url %q: a URL can't have spaces or control characters (write a space as %%20)", url)
}

// errLost is errf for a problem that leaves something out of the screen.
func (p *reportParser) errLost(line int, format string, args ...any) {
	p.probs = append(p.probs, Problem{Line: line, Msg: fmt.Sprintf(format, args...), lost: true})
}

// errAttr is the error for an attribute part name does not take.
func (p *reportParser) errAttr(line int, name, attr string) {
	if attr == "quiet" {
		p.errf(line, `<%s> has no attribute "quiet": quiet="y" goes on a <Section> or a <Fold>`, name)
		return
	}
	p.errf(line, "<%s> has no attribute %q", name, attr)
}

// Partial says whether some of the report could not be shown as written.
func Partial(probs []Problem) bool {
	for _, p := range probs {
		if p.lost {
			return true
		}
	}
	return false
}

// top is the innermost known part (unknown parts are transparent).
func (p *reportParser) top() *frame {
	for i := len(p.stack) - 1; i >= 0; i-- {
		if p.stack[i].n != nil {
			return p.stack[i]
		}
	}
	return &p.root
}

// add puts n into the part f holds it in.
func (p *reportParser) add(f *frame, n *Node) {
	p.wrap(n)
	switch {
	case f.n == nil:
		p.nodes = append(p.nodes, n)
	case f.name == "Item" || f.name == "Notice":
		f.n.Body = append(f.n.Body, n)
	default:
		f.n.Kids = append(f.n.Kids, n)
	}
}

// Parse reads the report. What cannot be read is reported as a
// Problem and the rest is still returned. err is set only if the parser
// itself failed (a bug); it never panics.
func Parse(src string) (nodes []*Node, probs []Problem, err error) {
	nodes, probs, _, err = ParseWithWarnings(src)
	return
}

// ParseWithWarnings also returns recoverable inline-mark diagnostics for check.
func ParseWithWarnings(src string) (nodes []*Node, probs, warnings []Problem, err error) {
	defer func() {
		if r := recover(); r != nil {
			nodes, probs, err = nil, nil, fmt.Errorf("could not read the report (pitboard bug): %v", r)
		}
	}()
	nodes, probs, warnings = parseReportUnsafe(src)
	return nodes, probs, warnings, nil
}

func parseReportUnsafe(src string) ([]*Node, []Problem, []Problem) {
	p := &reportParser{ids: map[string]int{}, root: frame{base: -1}}
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	for _, line := range markLines(lines) {
		p.last = line.number + strings.Count(line.text, "\n")
		p.line(line.number, line.text)
	}
	for len(p.stack) > 0 {
		f := p.stack[len(p.stack)-1]
		if !f.stray {
			p.errLost(f.line, "<%s> is not closed", f.name)
		}
		p.pop()
	}
	for _, l := range p.jumps {
		if p.ids[l.target] == 0 {
			p.errf(l.line, "jump to #%s: no row has id %q (a jump [text](#id) goes to an Item, Ask, Door, Notice or Fold of this report)", l.target, l.target)
		}
	}
	assignKeys(p.nodes)
	lookKeys(p.nodes)
	p.checkQuiet(p.nodes)
	setDepth(p.nodes, 0)
	sort.SliceStable(p.probs, func(i, j int) bool { return p.probs[i].Line < p.probs[j].Line })
	sort.SliceStable(p.warnings, func(i, j int) bool { return p.warnings[i].Line < p.warnings[j].Line })
	return p.nodes, p.probs, p.warnings
}

func (p *reportParser) line(no int, raw string) {
	trim := strings.TrimSpace(raw)

	// Inside Code everything up to </Code> is kept as it is.
	if f := p.innermost(); f != nil && f.name == "Code" && f.n != nil {
		if trim == "</Code>" {
			f.n.end = no
			p.pop()
			return
		}
		f.n.Code = append(f.n.Code, dedent(raw, f.indent))
		return
	}

	// A part name in the wrong case ("<item") is an error, read as the part.
	if m := reTagName.FindStringSubmatchIndex(trim); m != nil {
		name := trim[m[2]:m[3]]
		if canon := canonicalPart(name); canon != "" && canon != name {
			p.errf(no, "part names start with a capital letter: <%s>, not <%s>", canon, name)
			trim = trim[:m[2]] + canon + trim[m[3]:]
			raw = strings.Repeat(" ", len(raw)-len(strings.TrimLeft(raw, " \t"))) + trim
		}
	}

	p.indent = len(raw) - len(strings.TrimLeft(raw, " \t"))
	p.brk = strings.HasSuffix(raw, "  ") || strings.HasSuffix(trim, "\\")
	switch {
	case trim == "":
		f := p.top()
		f.para, f.list, f.cols, f.brk = nil, nil, nil, false
		f.gap = true
		return
	case strings.HasPrefix(trim, "</") && !inlineClose.MatchString(trim):
		m := reClose.FindStringSubmatch(trim)
		if m == nil {
			p.errLost(no, "malformed closing tag")
			return
		}
		p.close(no, m[1])
		if strings.TrimSpace(m[2]) != "" {
			p.errLost(no, "text after </%s> on the same line", m[1])
		}
		return
	case reOpenAny.MatchString(trim):
		p.open(no, raw, trim)
		return
	}
	// A text line may end the part it is in: "title</Item>".
	if m := p.partTail(trim); m != nil {
		p.text(no, m[1])
		p.close(no, p.partName(no, m[2]))
		return
	}
	p.text(no, trim)
}

func (p *reportParser) open(no int, raw, trim string) {
	m := reOpen.FindStringSubmatch(trim)
	if m != nil && m[1] == "Look" {
		p.openLook(no, raw, m[2], m[3])
		return
	}
	p.top().para, p.top().list, p.top().cols = nil, nil, nil
	if l := p.looking(); m != nil && m[1] != "Code" && l != nil {
		if _, known := parts[m[1]]; known {
			p.errf(no, `<Look> wraps lines of text only: put look="y" on the row instead (<%s> inside <Look>)`, m[1])
			l.held = true
		}
	}
	if m == nil {
		name := reOpenAny.FindStringSubmatch(trim)[1]
		gt := strings.IndexByte(trim, '>')
		if gt < 0 {
			p.errLost(no, "<%s tag is not closed with >", name)
			return
		}
		p.errLost(no, "malformed <%s> tag (attributes are name=\"value\")", name)
		// Keep reading as if it were an unknown part, so its closing tag
		// does not close something else; what it holds is still shown.
		p.stack = append(p.stack, &frame{name: name, line: no})
		p.rest(no, name, trim[gt+1:])
		return
	}
	name, attrText, rest := m[1], m[2], m[3]
	spec, known := parts[name]
	if !known {
		if name == "Link" {
			// The old name of Door: no compatibility, only the way on. Its
			// id still counts, so a jump to it says nothing more.
			p.errLost(no, "<Link> is now <Door>: rename the tag to <Door>, keeping its attributes")
			for _, a := range reAttr.FindAllStringSubmatch(attrText, -1) {
				if a[1] == "id" && p.ids[a[2]] == 0 {
					p.ids[a[2]] = no
				}
			}
		} else {
			p.errLost(no, "unknown part <%s> (parts: %s)", name, strings.Join(partNames, " "))
		}
		p.stack = append(p.stack, &frame{name: name, line: no})
		p.rest(no, name, rest)
		return
	}

	attrs := map[string]string{}
	for _, a := range reAttr.FindAllStringSubmatch(attrText, -1) {
		if _, ok := spec.attrs[a[1]]; !ok {
			p.errAttr(no, name, a[1])
			continue
		}
		if _, dup := attrs[a[1]]; dup {
			p.errf(no, "attribute %q given twice", a[1])
		}
		attrs[a[1]] = strings.NewReplacer("&quot;", `"`, "&amp;", "&").Replace(a[2])
	}
	for a, required := range spec.attrs {
		if required && attrs[a] == "" {
			p.errf(no, "<%s> needs %s=\"...\"", name, a)
		}
	}

	n := &Node{line: no}
	switch name {
	case "Title":
		n.Kind = KindTitle
	case "Section":
		n.Kind, n.Text = KindSection, attrs["title"]
	case "Fold":
		n.Kind, n.Text = KindDetails, attrs["title"]
	case "Item":
		switch attrs["state"] {
		case "", "todo":
			n.Kind = KindTodo
		case "doing":
			n.Kind = KindDoing
		case "done":
			n.Kind = KindDone
		default:
			n.Kind = KindTodo
			p.errf(no, "state %q: use todo, doing or done", attrs["state"])
		}
		n.Status, n.Reason = attrs["status"], attrs["note"]
	case "Ask":
		n.Kind = KindQuestion
	case "Notice":
		n.Kind = KindNotice
		if v, ok := attrs["at"]; ok {
			t, err := time.ParseInLocation(AtLayout, v, time.Local)
			if err != nil || t.Format(AtLayout) != v {
				// Strict: zero-padded (time.Parse takes 9:05 for 09:05).
				p.errf(no, "at %q: write the local time as YYYY-MM-DD HH:MM (date '+%%Y-%%m-%%d %%H:%%M')", v)
			} else {
				n.At = t
			}
		}
		if p.notices++; p.notices > maxNotices {
			p.errf(no, "at most %d <Notice> parts: say only what the person must know first", maxNotices)
		}
	case "Option":
		n.Kind, n.Label = KindChoice, attrs["key"]
	case "Door":
		n.Kind, n.Path, n.URL = KindDoor, attrs["path"], attrs["url"]
		switch {
		case (n.Path == "") == (n.URL == ""):
			p.errf(no, "<Door> needs exactly one of path=\"...\" or url=\"...\"")
		case n.URL != "" && Scheme(n.URL) == "":
			p.errf(no, "url %q: write a URL with its scheme (https://… or an app's own, e.g. myapp://…)", n.URL)
		case n.URL != "" && !Opens(n.URL):
			p.errShut(no, n.URL)
		case Unclean(n.URL):
			p.errUnclean(no, n.URL)
		}
	case "Code":
		n.Kind, n.Lang = KindCode, attrs["lang"]
	}
	if v, ok := attrs["wait"]; ok {
		switch {
		case v != "you":
			p.errf(no, "wait %q: the only value is \"you\" (it needs the person to move on)", v)
		case n.Kind == KindDone:
			p.errf(no, "a done <Item> waits for nobody: drop wait=\"you\"")
		default:
			n.Wait = v
		}
	}
	if _, ok := attrs["ask"]; ok {
		// y / n reactions are gone: a question is an Ask, answered by an
		// Option.
		p.errf(no, `ask="y" was removed: write an <Ask> with <Option>s instead (e.g. <Option key="a">入れる</Option> <Option key="b">見てから</Option>)`)
	}
	if v, ok := attrs["look"]; ok {
		// On an Ask, the yellow mark wins; not an error.
		if v != "y" {
			p.errf(no, "look %q: the only value is \"y\" (asking the person to read the line)", v)
		} else {
			n.Look = v
		}
	}
	if v, ok := attrs["quiet"]; ok {
		if v != "y" {
			p.errf(no, "quiet %q: the only value is \"y\" (the person need not read what is in it)", v)
		} else {
			n.Quiet = true
		}
	}
	if id := attrs["id"]; id != "" {
		switch {
		case !reIDForm.MatchString(id):
			p.errf(no, "id %q: use 1-16 of a-z 0-9 -", id)
		case p.ids[id] != 0:
			p.errf(no, "duplicate id %q (first on line %d)", id, p.ids[id])
		default:
			p.ids[id] = no
			n.ID = id
		}
	}

	parent := p.top()
	if !contains(spec.parents, parent.name) {
		where := "at the top level"
		if parent.name != "" {
			where = "inside <" + parent.name + ">"
		}
		p.errf(no, "<%s> cannot be %s", name, where)
		// Put it in the nearest part that may hold it, or at the top.
		parent = &p.root
		for i := len(p.stack) - 1; i >= 0; i-- {
			if f := p.stack[i]; f.n != nil && contains(spec.parents, f.name) {
				parent = f
				break
			}
		}
	}
	if name == "Option" && parent.name == "Ask" {
		if parent.keys == nil {
			parent.keys = map[string]bool{}
		}
		switch k := n.Label; {
		case k == "":
		case !reKeyForm.MatchString(k):
			p.errf(no, "Option key %q: use one letter a-z", k)
		case strings.Contains(ViewerKeys, k):
			p.errf(no, "Option key %q is a viewer key; do not use any of %s", k, ViewerKeyList())
		case parent.keys[k]:
			p.errf(no, "Option key %q used twice in this Ask", k)
		default:
			parent.keys[k] = true
		}
	}
	p.add(parent, n)
	if n.Text != "" {
		p.checkInline(no, n.Text)
	}
	if n.Reason != "" {
		p.checkInline(no, n.Reason)
	}

	indent := len(raw) - len(strings.TrimLeft(raw, " \t"))
	p.stack = append(p.stack, &frame{name: name, n: n, line: no, indent: indent, base: -1})
	if name == "Code" {
		if r := strings.TrimSpace(rest); r != "" {
			if r == "</Code>" {
				n.end = no
				p.pop()
			} else {
				p.errLost(no, "put the code on the lines after <Code>")
			}
		}
		return
	}
	p.rest(no, name, rest)
}

// openLook opens a <Look>: no part of its own, so the text around it goes
// on (a list too: wrapping one line of a list keeps it one list), but a
// paragraph ends at the tag. Text on the tag's line is at the tag's
// indentation.
func (p *reportParser) openLook(no int, raw, attrText, rest string) {
	for _, a := range reAttr.FindAllStringSubmatch(attrText, -1) {
		p.errAttr(no, "Look", a[1])
	}
	indent := len(raw) - len(strings.TrimLeft(raw, " \t"))
	f := &frame{name: "Look", line: no, indent: indent, shift: -1}
	top := p.top()
	switch {
	case p.looking() != nil:
		p.errf(no, "<Look> cannot be inside <Look>: one Look wraps all the lines to look at")
	case top.name == "Notice":
		p.errf(no, "<Look> cannot be inside <Notice> (a notice is always in view: it gets no marks)")
	case !contains(parts["Look"].parents, top.name):
		p.errf(no, "<Look> cannot be inside <%s>", top.name)
	default:
		f.look = &Look{StartLine: no}
	}
	top.para, top.brk = nil, false
	p.stack = append(p.stack, f)
	rest = strings.TrimSpace(rest)
	if rest == "" {
		return
	}
	p.indent = indent
	if m := p.partTail(rest); m != nil {
		p.text(no, m[1])
		p.close(no, p.partName(no, m[2]))
		return
	}
	p.text(no, rest)
}

// rest is what follows an opening tag on its line: the first line of text,
// possibly with the closing tag.
func (p *reportParser) rest(no int, name, rest string) {
	p.indent = -1
	rest = strings.TrimSpace(rest)
	if rest == "" {
		return
	}
	if m := p.partTail(rest); m != nil {
		p.text(no, m[1])
		p.close(no, p.partName(no, m[2]))
		return
	}
	p.text(no, rest)
}

func (p *reportParser) partTail(s string) []string {
	m := reTail.FindStringSubmatch(s)
	if m != nil {
		// An unknown part is transparent, but its own closer still ends it.
		if canonicalPart(m[2]) != "" {
			return m
		}
		for _, f := range p.stack {
			if f.name == m[2] {
				return m
			}
		}
	}
	return nil
}

// partName is a part name as written in a closing tag after text
// ("x</item>"): spelled in the wrong case, it is an error and read as the
// part, just as at the start of a line.
func (p *reportParser) partName(no int, name string) string {
	if canon := canonicalPart(name); canon != "" && canon != name {
		p.errf(no, "part names start with a capital letter: </%s>, not </%s>", canon, name)
		return canon
	}
	return name
}

func (p *reportParser) close(no int, name string) {
	for i := len(p.stack) - 1; i >= 0; i-- {
		if p.stack[i].name != name {
			continue
		}
		for len(p.stack)-1 > i {
			f := p.stack[len(p.stack)-1]
			if !f.stray {
				p.errLost(f.line, "<%s> is not closed (</%s> on line %d closes the part around it)", f.name, name, no)
			}
			p.pop()
		}
		if l := p.stack[i].look; l != nil {
			l.EndLine = no
		}
		if n := p.stack[i].n; n != nil {
			n.end = max(no, p.last)
		}
		p.pop()
		return
	}
	p.errf(no, "</%s> without an open <%s>", name, name)
}

// pop ends the innermost part and checks what it must hold.
func (p *reportParser) pop() {
	f := p.stack[len(p.stack)-1]
	p.stack = p.stack[:len(p.stack)-1]
	if f.name == "Look" {
		// The tag ends a paragraph (not a list), as it began one.
		top := p.top()
		top.para, top.brk = nil, false
		if f.look != nil && len(f.look.Lines) == 0 && !f.held {
			p.errf(f.line, "<Look> has no text: wrap the lines the person should look at")
		}
		return
	}
	n := f.n
	if n == nil {
		return
	}
	switch f.name {
	case "Title", "Item", "Ask", "Option", "Door":
		if strings.TrimSpace(n.Text) == "" {
			p.errf(f.line, "<%s> has no text", f.name)
		}
	}
	if f.name == "Door" && len(InlineLinks(n.Text)) > 0 {
		// A Door goes to one place: what its title links to would be a
		// second, opened by another digit than the Door's own.
		p.errf(f.line, "<Door> goes to one place, its path or url: its title can't hold a link or a jump ([text](...), a bare URL, [text](#id)); put another place in a Door of its own, or in the text of an Item")
	}
	if f.name == "Ask" {
		c := 0
		for _, k := range n.Kids {
			if k.Kind == KindChoice {
				c++
			}
		}
		if c < 2 {
			p.errf(f.line, "<Ask> needs 2 or more <Option>")
		}
	}
}

// text is one line of text inside the innermost part.
func (p *reportParser) text(no int, s string) {
	s = strings.TrimSpace(s)
	if s == "" {
		return
	}
	s, opens, closes := p.inlineLooks(no, s)
	defer func() {
		// What the misplaced tags meant, so that one error is said: a
		// Look opened goes on to its </Look>, one closed ends here.
		for range opens - closes {
			p.stack = append(p.stack, &frame{name: "Look", line: no, indent: max(p.indent, 0), shift: -1, held: true, stray: true})
		}
		for range closes - opens {
			if l := p.looking(); l != nil {
				p.close(no, "Look")
			}
		}
	}()
	if s == "" {
		return
	}
	f := p.top()
	spec := parts[f.name]
	switch {
	case spec.oneLine:
		if f.n.Text != "" {
			p.errf(no, "<%s> takes one line of text", f.name)
		}
		f.n.Text = joinLines(f.n.Text, s)
		p.checkInline(no, s)
		return
	case (f.name == "Item" || f.name == "Ask" || f.name == "Notice") && !f.titled:
		if l := p.looking(); l != nil && l.look != nil {
			p.errf(no, `<Look> wraps the contents of an <%s>, not its title: put look="y" on it instead`, f.name)
		}
		f.n.Text, f.titled = s, true
		p.checkInline(no, s)
		return
	case f.name == "Ask":
		p.errLost(no, "<Ask> holds its question and <Option> parts only")
		return
	}
	p.block(no, f, s)
}

// reInlineLook finds the tags of a Look written inside a line of text
// (not in a code span: a code span is matched first and skipped).
var reInlineLook = regexp.MustCompile("`[^`]+`|</?Look>|" + markTagPattern)

// reListLook is a list line whose text starts with <Look>.
var reListLook = regexp.MustCompile(`^(-|[0-9]{1,3}\.)\s+<Look>`)

// inlineLooks takes the tags of a Look out of a line of text, where they
// do not belong (a Look wraps whole lines: its tags start a line, and
// </Look> may end one, both read before this), and says so once: as the
// title of a part, that a Look cannot wrap a title. It returns the text
// without them and how many opened and closed.
func (p *reportParser) inlineLooks(no int, s string) (string, int, int) {
	opens, closes := 0, 0
	if !strings.Contains(s, "Look>") {
		return s, 0, 0
	}
	var rendered strings.Builder
	for rest := s; rest != ""; {
		m := reInlineLook.FindStringIndex(rest)
		if m == nil {
			rendered.WriteString(rest)
			break
		}
		rendered.WriteString(rest[:m[0]])
		tag := rest[m[0]:m[1]]
		switch tag {
		case "<Look>":
			opens++
		case "</Look>":
			closes++
		default:
			if tag[0] == '<' {
				_, size := readMark(rest[m[0]:], len(tag))
				m[1] = m[0] + size
			}
			rendered.WriteString(rest[m[0]:m[1]])
		}
		rest = rest[m[1]:]
	}
	out := rendered.String()
	if opens+closes == 0 {
		return s, 0, 0
	}
	f := p.top()
	switch {
	case (f.name == "Item" || f.name == "Ask" || f.name == "Notice") && !f.titled:
		p.errf(no, `<Look> wraps the contents of an <%s>, not its title: put look="y" on it instead`, f.name)
	case parts[f.name].oneLine:
		p.errf(no, "<Look> wraps whole lines of text (in an Item's contents, a Section or a Fold), not the text of a <%s>", f.name)
	case reListLook.MatchString(s):
		// "- <Look>two</Look>": the list line is what to wrap.
		line := strings.Join(strings.Fields(out), " ")
		if r := []rune(line); len(r) > 40 {
			line = string(r[:39]) + "…"
		}
		p.errf(no, "<Look> wraps whole lines, not part of one: wrap the list line, with the tags on lines of their own: \"<Look>\" / \"%s\" / \"</Look>\"", line)
	default:
		p.errf(no, "<Look> wraps whole lines, not part of one: put <Look> at the start of a line and </Look> at the start or end of one (around the lines you changed)")
	}
	return strings.Join(strings.Fields(out), " "), opens, closes
}

// block is a line of text in a part that holds text (not a title): a
// paragraph line, a list line, or the continuation of one.
func (p *reportParser) block(no int, f *frame, s string) {
	brk := p.brk
	if brk && strings.HasSuffix(s, "\\") {
		s = strings.TrimSpace(strings.TrimSuffix(s, "\\"))
	}
	// Inside a Look, the lines count as written at the tag's depth when
	// they are indented under it: how much deeper than the tag its first
	// line is, is taken off them all. Written at the tag's depth, nothing
	// is (a tag put where a nested line goes keeps the line nested).
	if l := p.looking(); l != nil && p.indent >= 0 {
		if l.shift < 0 {
			l.shift = max(p.indent-l.indent, 0)
		}
		p.indent = max(p.indent-l.shift, min(p.indent, l.indent))
	}
	// Indentation counts from the part's first text line.
	rel := 0
	if p.indent >= 0 {
		if f.base < 0 {
			f.base = p.indent
		}
		rel = max(p.indent-f.base, 0)
	}
	gap := f.gap
	f.gap = false
	join := func(n *Node) {
		// After a line break, or after a list line that is only a bold
		// head word ("- **XDG**"), the next line starts a line of its own.
		if f.brk || (n.Kind == KindPlain && reSubHead.MatchString(n.Text)) {
			n.Text += "\n" + s
		} else {
			n.Text = joinLines(n.Text, s)
		}
		f.brk = p.checkInline(no, s) || brk
	}

	num, body, isList := "", "", false
	switch {
	case strings.HasPrefix(s, "- "):
		body, isList = strings.TrimSpace(s[2:]), true
	case s == "-":
		isList = true
	default:
		if m := reNumbered.FindStringSubmatch(s); m != nil {
			num, body, isList = m[1], strings.TrimSpace(m[2]), true
		}
	}
	if isList {
		// The level: a sibling of an open list line written at the same
		// place; a child when indented to where the text of the line above
		// starts (under "1. " that is 3, as Markdown writes it); else 2
		// spaces per level.
		level, placed := 0, false
		for j, c := range f.cols {
			if c == rel {
				level, placed = j, true
			}
		}
		if k := len(f.list); !placed && k > 0 && f.list[k-1].Num != "" && rel == f.cols[k-1]+len(f.list[k-1].Num)+1 {
			level, placed = k, true
		}
		if !placed {
			if rel%2 != 0 {
				p.errf(no, "list lines are indented by 2 spaces per level (this one by %d)", rel)
			}
			level = rel / 2
		}
		if level > maxListLevel {
			p.errf(no, "lists nest %d levels at most", maxListLevel+1)
			level = maxListLevel
		}
		level = min(level, len(f.list)) // no skipping a level
		n := &Node{Kind: KindPlain, Text: body, Num: num, Level: level, line: no, Gap: gap}
		brk = p.checkInline(no, body) || brk
		if level == 0 {
			p.add(f, n)
		} else {
			parent := f.list[level-1]
			parent.Subs = append(parent.Subs, n)
			p.wrap(n)
		}
		f.list = append(f.list[:level], n)
		f.cols = append(f.cols[:level], rel)
		f.para, f.brk = nil, brk
		return
	}
	// Under a list line, a line indented past its mark continues it.
	if k := len(f.list); k > 0 && rel > f.cols[k-1] {
		if l := p.looking(); l != nil && l.look != nil && f.list[k-1].Wrap != l.look {
			p.errf(no, `the lines in <Look> continue the list line above it, outside the Look: put a blank line before <Look>, start the line with "- ", or wrap the list line too`)
			l.held = true
		}
		join(f.list[k-1])
		return
	}
	f.list, f.cols = nil, nil
	if reSubHead.MatchString(s) {
		n := &Node{Kind: KindPara, Text: s, Head: true, line: no, Gap: gap}
		p.add(f, n)
		p.checkInline(no, n.InlineText())
		f.para, f.brk = nil, false
		return
	}
	// A paragraph goes on, unless the line starts with a head word
	// ("**word**: ..."), which starts a paragraph of its own.
	if f.para != nil && !reHeadWord.MatchString(s) {
		join(f.para)
		return
	}
	f.para = &Node{Kind: KindPara, Text: s, line: no, Gap: gap}
	f.brk = p.checkInline(no, s) || brk
	p.add(f, f.para)
}

// looking is the frame of the <Look> that text read now is in: the
// innermost Look with no part opened inside it (nil when none).
func (p *reportParser) looking() *frame {
	for i := len(p.stack) - 1; i >= 0; i-- {
		f := p.stack[i]
		if f.name == "Look" && f.n == nil {
			return f
		}
		if f.n != nil {
			return nil
		}
	}
	return nil
}

// wrap marks n, a line of text, with the <Look> it is read in.
func (p *reportParser) wrap(n *Node) {
	if n.Kind != KindPara && n.Kind != KindPlain && n.Kind != KindCode {
		return
	}
	if f := p.looking(); f != nil && f.look != nil {
		n.Wrap = f.look
		f.look.Lines = append(f.look.Lines, n)
	}
}

func (p *reportParser) innermost() *frame {
	if len(p.stack) == 0 {
		return nil
	}
	return p.stack[len(p.stack)-1]
}

// canonicalPart is the part name spelled as it should be, or "".
func canonicalPart(name string) string {
	for k := range parts {
		if strings.EqualFold(k, name) {
			return k
		}
	}
	return ""
}

// dedent removes up to n leading spaces or tabs.
func dedent(s string, n int) string {
	i := 0
	for i < len(s) && i < n && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	return s[i:]
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}
