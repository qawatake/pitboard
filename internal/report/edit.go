package report

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// Editing the report a row at a time: what 'pitboard show', 'set', 'new',
// 'ask' and 'rm' do. The source is changed as text, line by line, so
// everything the edit does not touch stays as the AI wrote it.

// Attr is an attribute to set on a part; an empty Value removes it.
type Attr struct{ Name, Value string }

// Place is where a row goes: into a Section or Fold (In: a Fold's id, or
// the title or its start; at its end, or before its first row with Top),
// or before or after another row (by id). At most one of In, Before and
// After.
type Place struct {
	In            string
	Top           bool
	Before, After string
}

func (p Place) empty() bool { return p.In == "" && p.Before == "" && p.After == "" }

// Edit is what to change in one row.
type Edit struct {
	Attrs []Attr
	// Title, when HasTitle, is the row's new first line (for a Section or
	// Fold: its title attribute).
	Title    string
	HasTitle bool
	// Add is lines to add to the row's contents (a "- " line, a
	// paragraph); a line may hold several, split at newlines.
	Add []string
	// Clear takes out the contents' lines of text before Add (an Item's
	// lines after its title; a Section's or Fold's text, not its rows).
	Clear bool
	Place Place
	// Quiet leaves the row unmarked: no look="y" for a new or retitled
	// row, no <Look> around added lines (for progress lines). A row that
	// ends up in a quiet="y" part is always left unmarked.
	Quiet bool
	// Unread is the marked lines of the report the person has not read
	// (the row, or a line of its <Look>), each with how to say which it
	// is. Asked only when the edit would take marks off (nil: all read).
	Unread func(nodes []*Node) map[*Node]string
}

// EditError is an edit that would add problems to the report, or hide from
// the person what they have not read: nothing is written.
type EditError struct {
	Probs []string
	// Unread is the marks not read yet that quiet="y" would take off.
	Unread []string
}

func (e *EditError) Error() string {
	var out []string
	if len(e.Unread) > 0 {
		out = append(out, `not written: the person has not read these yet, and nothing in quiet="y" is marked for them:`)
		out = append(out, e.Unread...)
		out = append(out, `Keep them outside quiet="y" until the person has read them.`)
	}
	if len(e.Probs) > 0 {
		out = append(out, "not written: the edit would make the report wrong:")
		out = append(out, e.Probs...)
	}
	return strings.Join(out, "\n")
}

// Span is the 1-based lines a part is written on, from its opening tag to
// its closing one (the same line for a part on one line); 0 for a line of
// text or a part left open.
func (n *Node) Span() (start, end int) { return n.line, n.end }

// partKinds are the rows written as a part of their own.
func partRow(n *Node) bool {
	switch n.Kind {
	case KindTodo, KindDoing, KindDone, KindQuestion, KindDoor, KindDetails, KindNotice:
		return true
	}
	return false
}

// tagName is the part name n is written with.
func tagName(n *Node) string {
	switch n.Kind {
	case KindTitle:
		return "Title"
	case KindSection:
		return "Section"
	case KindTodo, KindDoing, KindDone:
		return "Item"
	case KindQuestion:
		return "Ask"
	case KindChoice:
		return "Option"
	case KindDoor:
		return "Door"
	case KindDetails:
		return "Fold"
	case KindNotice:
		return "Notice"
	case KindCode:
		return "Code"
	}
	return ""
}

type doc struct {
	lines []string
	nodes []*Node
	probs []Problem
}

func load(src string) (*doc, error) {
	src = strings.ReplaceAll(src, "\r\n", "\n")
	nodes, probs, err := Parse(src)
	if err != nil {
		return nil, err
	}
	return &doc{lines: strings.Split(src, "\n"), nodes: nodes, probs: probs}, nil
}

func (d *doc) src() string { return strings.Join(d.lines, "\n") }

// row is the part with id.
func (d *doc) row(id string) (*Node, error) {
	if id == "" {
		return nil, errors.New("no id given")
	}
	var found *Node
	WalkAll(d.nodes, func(n *Node) {
		if found == nil && n.ID == id && partRow(n) {
			found = n
		}
	})
	if found == nil {
		return nil, noRow(id)
	}
	if found.end == 0 {
		return nil, fmt.Errorf("<%s id=%q> is not closed: fix it first (pitboard check)", tagName(found), id)
	}
	return found, nil
}

func noRow(id string) error {
	return fmt.Errorf("no row has id %q (pitboard show lists them)", id)
}

var reCount = regexp.MustCompile(`^(.*\S)\s*\((\d+)\)$`)

// Container finds a Section or Fold by a Fold's id, its title, or the
// start of its title (case is ignored; a count like "(3)" at the end of
// a title need not be given).
func Container(nodes []*Node, where string) (*Node, error) {
	if strings.TrimSpace(where) == "" {
		return nil, errors.New("no Section or Fold given")
	}
	var all []*Node
	WalkAll(nodes, func(n *Node) {
		if n.Kind == KindSection || n.Kind == KindDetails {
			all = append(all, n)
		}
	})
	for _, n := range all {
		if n.ID != "" && n.ID == where {
			return n, nil
		}
	}
	w := strings.ToLower(strings.TrimSpace(where))
	base := func(t string) string {
		t = strings.ToLower(strings.TrimSpace(t))
		if m := reCount.FindStringSubmatch(t); m != nil {
			return m[1]
		}
		return t
	}
	pick := func(match func(string) bool) []*Node {
		var out []*Node
		for _, n := range all {
			if match(n.Text) {
				out = append(out, n)
			}
		}
		return out
	}
	for _, try := range []func(string) bool{
		func(t string) bool { return strings.ToLower(strings.TrimSpace(t)) == w || base(t) == w },
		func(t string) bool { return strings.HasPrefix(strings.ToLower(strings.TrimSpace(t)), w) },
	} {
		switch got := pick(try); {
		case len(got) == 1:
			return got[0], nil
		case len(got) > 1:
			var ts []string
			for _, n := range got {
				ts = append(ts, fmt.Sprintf("%q", n.Text))
			}
			return nil, fmt.Errorf("%q matches %s: say more of the title", where, strings.Join(ts, ", "))
		}
	}
	var ts []string
	for _, n := range all {
		t := fmt.Sprintf("%q", n.Text)
		if n.ID != "" {
			t += " (" + n.ID + ")"
		}
		ts = append(ts, t)
	}
	return nil, fmt.Errorf("no Section or Fold %q (there are: %s)", where, strings.Join(ts, ", "))
}

func leading(s string) string { return s[:len(s)-len(strings.TrimLeft(s, " \t"))] }

func blank(s string) bool { return strings.TrimSpace(s) == "" }

// tag is an opening tag's line taken apart.
type tag struct {
	indent, name string
	attrs        []Attr
	rest         string
}

func splitTag(line string) (tag, bool) {
	m := reOpen.FindStringSubmatch(strings.TrimSpace(line))
	if m == nil {
		return tag{}, false
	}
	t := tag{indent: leading(line), name: m[1], rest: m[3]}
	for _, a := range reAttr.FindAllStringSubmatch(m[2], -1) {
		t.attrs = append(t.attrs, Attr{a[1], a[2]})
	}
	return t, true
}

func (t tag) String() string {
	var b strings.Builder
	b.WriteString(t.indent + "<" + t.name)
	for _, a := range t.attrs {
		fmt.Fprintf(&b, ` %s="%s"`, a.Name, a.Value)
	}
	b.WriteString(">" + t.rest)
	return b.String()
}

func attrValue(v string) string { return strings.ReplaceAll(v, `"`, "&quot;") }

func (t *tag) set(name, value string) {
	for i, a := range t.attrs {
		if a.Name == name {
			if value == "" {
				t.attrs = append(t.attrs[:i], t.attrs[i+1:]...)
			} else {
				t.attrs[i].Value = attrValue(value)
			}
			return
		}
	}
	if value != "" {
		t.attrs = append(t.attrs, Attr{name, attrValue(value)})
	}
}

func (t *tag) has(name string) bool {
	for _, a := range t.attrs {
		if a.Name == name {
			return true
		}
	}
	return false
}

func oneLine(s string) error {
	if strings.ContainsAny(s, "\n\r") {
		return errors.New("a title is one line")
	}
	return nil
}

// SetRow changes the row with id: its attributes, its title, lines added
// to its contents, where it is. When it becomes quiet (moved into a
// quiet="y" part, or given quiet="y"), the marks the person has read come
// off it, and one they have not read refuses the edit.
func SetRow(src, id string, e Edit) (string, error) {
	out, quiet, err := setRow(src, id, e)
	if err != nil {
		return "", err
	}
	if !quiet {
		return finish(src, out)
	}
	// Again, without the marks it had and those the edit would add.
	from, unread, err := unmark(src, id, e.Unread)
	if err != nil {
		return "", err
	}
	e.Quiet = true
	if out, _, err = setRow(from, id, e); err != nil {
		return "", err
	}
	out, err = finish(src, out)
	if len(unread) == 0 {
		return out, err
	}
	refused := &EditError{}
	if err != nil && !errors.As(err, &refused) {
		return "", err
	}
	refused.Unread = unread
	return "", refused
}

// setRow is SetRow before the marks it had and the check; quiet says
// whether the row ends up a quiet="y" part or in one.
func setRow(src, id string, e Edit) (out string, quiet bool, err error) {
	d, err := load(src)
	if err != nil {
		return "", false, err
	}
	counts := foldCounts(d.nodes)
	n, err := d.target(id)
	if err != nil {
		return "", false, err
	}
	around, own := inQuiet(n.Up), n.Quiet
	name := tagName(n)
	start := n.line - 1
	t, ok := splitTag(d.lines[start])
	if !ok {
		return "", false, fmt.Errorf("line %d: cannot read the <%s> tag", n.line, name)
	}
	newState, newStatus := false, false
	for _, a := range e.Attrs {
		t.set(a.Name, a.Value)
		newState = newState || a.Name == "state"
		newStatus = newStatus || a.Name == "status"
		if a.Name == "quiet" && (name == "Section" || name == "Fold") {
			own = a.Value == "y"
		}
	}
	if newState && !newStatus {
		// A status says what the state does not; a new state makes it stale.
		t.set("status", "")
	}
	if e.HasTitle {
		if err := oneLine(e.Title); err != nil {
			return "", false, err
		}
		switch name {
		case "Fold", "Section":
			t.set("title", e.Title)
		default:
			if err := d.setTitle(n, &t, e.Title); err != nil {
				return "", false, err
			}
		}
		if !e.Quiet && name != "Ask" && name != "Notice" && name != "Section" && !t.has("look") {
			t.set("look", "y")
		}
	}
	d.lines[start] = t.String()
	if e.Clear || len(e.Add) > 0 {
		if name == "Ask" || name == "Door" {
			return "", false, fmt.Errorf("a %s holds no lines of text (put them in an Item)", name)
		}
	}
	if e.Clear {
		// n is not looked for again: its title may be a new one by now.
		d.clear(n, name)
	}
	if len(e.Add) > 0 {
		// A Notice is always in view: it takes no marks.
		if err := d.addLines(n, name, e.Add, !e.Quiet && name != "Notice"); err != nil {
			return "", false, err
		}
	}
	out = d.src()
	if !e.Place.empty() {
		if name == "Section" {
			return "", false, errors.New("a Section stays where it is (it is at the top level)")
		}
		if n.ID != id { // found by its title: only a row with an id moves
			return "", false, noRow(id)
		}
		if out, around, err = moveRow(out, id, e.Place); err != nil {
			return "", false, err
		}
	}
	given := 0
	if e.HasTitle && n.ID == "" && newBase(n.Text, e.Title) {
		given = n.line // still its line: without an id it did not move
	}
	return recount(out, counts, given), around || own, nil
}

// target is the row with id, or else a Section or Fold (as Container
// finds it).
func (d *doc) target(id string) (*Node, error) {
	n, err := d.row(id)
	if err == nil {
		return n, nil
	}
	c, cerr := Container(d.nodes, id)
	if cerr != nil {
		return nil, err
	}
	if c.end == 0 || c.end == c.line {
		return nil, fmt.Errorf("%q has no closing line of its own", c.Text)
	}
	return c, nil
}

// clear takes out n's lines of text: an Item's contents after its title,
// or the text of a Section or Fold (the rows in it stay). n.end is then
// the closing tag's new line; the lines of the nodes after it are stale.
func (d *doc) clear(n *Node, name string) {
	start, end := n.line-1, n.end-1
	if start == end {
		return
	}
	closing := "</" + name + ">"
	if name == "Item" || name == "Notice" {
		keep := start // the title's line
		if t, _ := splitTag(d.lines[start]); strings.TrimSpace(t.rest) == "" {
			for j := start + 1; j < end; j++ {
				if !blank(d.lines[j]) {
					keep = j
					break
				}
			}
		}
		if strings.HasSuffix(strings.TrimSpace(d.lines[keep]), closing) {
			return
		}
		d.lines = splice(d.lines, keep+1, end+1, []string{leading(d.lines[start]) + closing})
		n.end = keep + 2
		return
	}
	in := map[int]bool{}
	for _, k := range n.Kids {
		if partRow(k) && k.line > 0 && k.end > 0 {
			for j := k.line - 1; j < k.end; j++ {
				in[j] = true
			}
		}
	}
	// Between the tags: the rows, one blank line where text or blank
	// lines were between them, none at the start or the end.
	var mid []string
	for j := start + 1; j < end; j++ {
		switch {
		case in[j]:
			mid = append(mid, d.lines[j])
		case len(mid) > 0 && !blank(mid[len(mid)-1]):
			mid = append(mid, "")
		}
	}
	for len(mid) > 0 && blank(mid[len(mid)-1]) {
		mid = mid[:len(mid)-1]
	}
	d.lines = splice(d.lines, start+1, end, mid)
	n.end = start + len(mid) + 2
}

// setTitle puts title in place of n's first line of text.
func (d *doc) setTitle(n *Node, t *tag, title string) error {
	closing := "</" + t.name + ">"
	if strings.TrimSpace(t.rest) != "" {
		if strings.HasSuffix(strings.TrimSpace(t.rest), closing) {
			t.rest = title + closing
		} else {
			t.rest = title
		}
		return nil
	}
	for j := n.line; j < n.end; j++ {
		l := d.lines[j]
		if blank(l) || strings.TrimSpace(l) == closing {
			continue
		}
		tail := ""
		if strings.HasSuffix(strings.TrimSpace(l), closing) {
			tail = closing
		}
		d.lines[j] = leading(l) + title + tail
		return nil
	}
	t.rest = title
	return nil
}

// addLines adds lines to the end of n's contents, in a <Look> when look.
func (d *doc) addLines(n *Node, name string, add []string, look bool) error {
	start, end := n.line-1, n.end-1
	indent := leading(d.lines[start])
	inner := indent + "  "
	for j := start + 1; j < end; j++ {
		if !blank(d.lines[j]) {
			inner = leading(d.lines[j])
			break
		}
	}
	var block []string
	if look {
		block = append(block, inner+"<Look>")
	}
	for _, a := range add {
		for _, l := range strings.Split(a, "\n") {
			if blank(l) {
				block = append(block, "")
				continue
			}
			block = append(block, inner+strings.TrimRight(l, " \t"))
		}
	}
	if look {
		block = append(block, inner+"</Look>")
	}
	closing := "</" + name + ">"
	var repl []string
	at := end
	switch last := d.lines[end]; {
	case strings.TrimSpace(last) == closing && start != end:
		repl = append(block, last)
	default:
		// The closing tag ends a line of text (or the tag's own line).
		i := strings.LastIndex(last, closing)
		if i < 0 {
			return fmt.Errorf("line %d: no %s to add lines before; fix it first (pitboard check)", end+1, closing)
		}
		repl = append([]string{strings.TrimRight(last[:i], " \t")}, block...)
		repl = append(repl, indent+closing)
	}
	d.lines = splice(d.lines, at, at+1, repl)
	return nil
}

func splice(lines []string, from, to int, repl []string) []string {
	out := make([]string, 0, len(lines)-(to-from)+len(repl))
	out = append(out, lines[:from]...)
	out = append(out, repl...)
	return append(out, lines[to:]...)
}

// cut takes lines [from, to) out, and a blank line it leaves doubled.
func cut(lines []string, from, to int) []string {
	lines = splice(lines, from, to, nil)
	if from > 0 && from < len(lines) && blank(lines[from-1]) && blank(lines[from]) {
		lines = splice(lines, from, from+1, nil)
	}
	return lines
}

// place is where lines go for p: the line index to insert before and the
// indentation of a row there. quiet says whether that is in a quiet="y"
// part.
func (d *doc) place(p Place, moving string) (at int, indent string, quiet bool, err error) {
	n := 0
	for _, s := range []string{p.In, p.Before, p.After} {
		if s != "" {
			n++
		}
	}
	switch {
	case n == 0:
		return 0, "", false, errors.New("say where: --in SECTION (a title, its start, or a Fold's id), --before ID or --after ID")
	case n > 1:
		return 0, "", false, errors.New("give one of --in, --before and --after")
	case p.Top && p.In == "":
		return 0, "", false, errors.New("--top goes with --in")
	}
	if id := p.Before + p.After; id != "" {
		if id == moving {
			return 0, "", false, fmt.Errorf("%s cannot go next to itself", id)
		}
		r, err := d.row(id)
		if err != nil {
			return 0, "", false, err
		}
		indent := leading(d.lines[r.line-1])
		if p.Before != "" {
			return r.line - 1, indent, inQuiet(r.Up), nil
		}
		return r.end, indent, inQuiet(r.Up), nil
	}
	c, err := Container(d.nodes, p.In)
	if err != nil {
		return 0, "", false, err
	}
	if c.end == 0 || c.end == c.line {
		return 0, "", false, fmt.Errorf("%q has no closing line of its own to put a row before", c.Text)
	}
	indent = leading(d.lines[c.line-1]) + "  "
	var first *Node
	for _, k := range c.Kids {
		if partRow(k) && k.line > 0 {
			if first == nil {
				first = k
			}
		}
	}
	if first != nil {
		indent = leading(d.lines[first.line-1])
	}
	if p.Top && first != nil {
		return first.line - 1, indent, inQuiet(c), nil
	}
	return c.end - 1, indent, inQuiet(c), nil
}

// reindent moves block (written at from) to the indentation to.
func reindent(block []string, from, to string) []string {
	out := make([]string, len(block))
	for i, l := range block {
		switch {
		case blank(l):
			out[i] = ""
		case strings.HasPrefix(l, from):
			out[i] = to + l[len(from):]
		default:
			out[i] = to + strings.TrimLeft(l, " \t")
		}
	}
	return out
}

// moveRow moves the row with id to p; quiet says whether that is in a
// quiet="y" part.
func moveRow(src, id string, p Place) (out string, quiet bool, err error) {
	d, err := load(src)
	if err != nil {
		return "", false, err
	}
	n, err := d.row(id)
	if err != nil {
		return "", false, err
	}
	if p.In != "" {
		if c, err := Container(d.nodes, p.In); err == nil {
			for u := c; u != nil; u = u.Up {
				if u == n {
					return "", false, fmt.Errorf("%s cannot go into itself", id)
				}
			}
		}
	}
	block := append([]string(nil), d.lines[n.line-1:n.end]...)
	from := leading(block[0])
	rest, err := load(strings.Join(cut(d.lines, n.line-1, n.end), "\n"))
	if err != nil {
		return "", false, err
	}
	at, indent, quiet, err := rest.place(p, id)
	if err != nil {
		return "", false, err
	}
	rest.lines = splice(rest.lines, at, at, reindent(block, from, indent))
	return rest.src(), quiet, nil
}

// NewItem adds an Item at e.Place: <Item id="id">title</Item>, with
// e.Attrs, look="y" unless e.Quiet or in a quiet="y" part, and e.Add as
// its contents.
func NewItem(src, id, title string, e Edit) (string, error) {
	if err := oneLine(title); err != nil {
		return "", err
	}
	t := tag{name: "Item", attrs: []Attr{{"id", id}}}
	for _, a := range e.Attrs {
		t.set(a.Name, a.Value)
	}
	t.rest = title
	block := func(quiet bool) []string {
		if !e.Quiet && !quiet && !t.has("look") {
			t.set("look", "y")
		}
		if len(e.Add) == 0 {
			return []string{t.String() + "</Item>"}
		}
		block := []string{t.String()}
		for _, a := range e.Add {
			for _, l := range strings.Split(a, "\n") {
				if blank(l) {
					block = append(block, "")
				} else {
					block = append(block, "  "+strings.TrimRight(l, " \t"))
				}
			}
		}
		return append(block, "</Item>")
	}
	return insertNew(src, id, block, e.Place)
}

// NewAsk adds an Ask at place: the question, then an Option for each of
// options (Name is its key, Value its text).
func NewAsk(src, id, question string, options []Attr, place Place) (string, error) {
	if err := oneLine(question); err != nil {
		return "", err
	}
	block := []string{fmt.Sprintf(`<Ask id="%s">%s`, id, question)}
	for _, o := range options {
		if err := oneLine(o.Value); err != nil {
			return "", err
		}
		block = append(block, fmt.Sprintf(`  <Option key="%s">%s</Option>`, o.Name, o.Value))
	}
	block = append(block, "</Ask>")
	return insertNew(src, id, func(bool) []string { return block }, place)
}

// insertNew puts a new part at p: block is its lines, given whether that
// is in a quiet="y" part.
func insertNew(src, id string, block func(quiet bool) []string, p Place) (string, error) {
	d, err := load(src)
	if err != nil {
		return "", err
	}
	if !reIDForm.MatchString(id) {
		return "", fmt.Errorf("id %q: use 1-16 of a-z 0-9 -", id)
	}
	taken := false
	WalkAll(d.nodes, func(n *Node) { taken = taken || n.ID == id })
	if taken {
		return "", fmt.Errorf("id %q is taken (pitboard set %s ... changes that row)", id, id)
	}
	counts := foldCounts(d.nodes)
	at, indent, quiet, err := d.place(p, "")
	if err != nil {
		return "", err
	}
	d.lines = splice(d.lines, at, at, reindent(block(quiet), "", indent))
	return finish(src, recount(d.src(), counts, 0))
}

// RemoveRows takes the rows with ids out of the report.
func RemoveRows(src string, ids []string) (string, error) {
	out := src
	var counts map[string]bool
	for i, id := range ids {
		d, err := load(out)
		if err != nil {
			return "", err
		}
		if i == 0 {
			counts = foldCounts(d.nodes)
		}
		n, err := d.row(id)
		if err != nil {
			return "", err
		}
		out = strings.Join(cut(d.lines, n.line-1, n.end), "\n")
	}
	return finish(src, recount(out, counts, 0))
}

// RowSource is the row with id, or a Section or Fold (as Container finds
// it), as written in the report, its indentation taken off.
func RowSource(src, id string) (string, error) {
	d, err := load(src)
	if err != nil {
		return "", err
	}
	n, err := d.row(id)
	if err != nil {
		c, cerr := Container(d.nodes, id)
		if cerr != nil {
			return "", err
		}
		if c.end == 0 {
			return "", fmt.Errorf("%q is not closed: fix it first (pitboard check)", c.Text)
		}
		n = c
	}
	block := d.lines[n.line-1 : n.end]
	return strings.Join(reindent(block, leading(block[0]), ""), "\n"), nil
}

// foldCounts is the Sections and Folds whose title ends in the number of
// rows they hold, "Decided (3)": those are counted again after an edit.
func foldCounts(nodes []*Node) map[string]bool {
	out := map[string]bool{}
	WalkAll(nodes, func(n *Node) {
		if n.Kind != KindSection && n.Kind != KindDetails {
			return
		}
		if m := reCount.FindStringSubmatch(n.Text); m != nil && m[2] == fmt.Sprint(rowsIn(n)) {
			out[countKey(n, m[1])] = true
		}
	})
	return out
}

func countKey(n *Node, base string) string {
	if n.ID != "" {
		return "id:" + n.ID
	}
	return "title:" + base
}

func rowsIn(n *Node) int {
	c := 0
	for _, k := range n.Kids {
		if partRow(k) {
			c++
		}
	}
	return c
}

// newBase says whether title, given in place of old, ends in a number
// after other words than old does.
func newBase(old, title string) bool {
	o, t := reCount.FindStringSubmatch(old), reCount.FindStringSubmatch(title)
	return t != nil && (o == nil || o[1] != t[1])
}

// recount sets the count in the titles of counts to the rows they hold.
// The part on line given is left as it is: its title is a new one, not the
// one in counts (0: none).
func recount(src string, counts map[string]bool, given int) string {
	if len(counts) == 0 {
		return src
	}
	d, err := load(src)
	if err != nil {
		return src
	}
	WalkAll(d.nodes, func(n *Node) {
		if n.Kind != KindSection && n.Kind != KindDetails || n.line == 0 || n.line == given {
			return
		}
		m := reCount.FindStringSubmatch(n.Text)
		if m == nil || !counts[countKey(n, m[1])] {
			return
		}
		want := fmt.Sprintf("%s (%d)", m[1], rowsIn(n))
		if want == n.Text {
			return
		}
		if t, ok := splitTag(d.lines[n.line-1]); ok {
			t.set("title", want)
			d.lines[n.line-1] = t.String()
		}
	})
	return d.src()
}

var reDigits = regexp.MustCompile(`\d+`)

// finish is after, when it adds no problem to before's.
func finish(before, after string) (string, error) {
	_, pb, err := Parse(before)
	if err != nil {
		return "", err
	}
	_, pa, err := Parse(after)
	if err != nil {
		return "", err
	}
	had := map[string]int{}
	for _, p := range pb {
		had[reDigits.ReplaceAllString(p.Msg, "#")]++
	}
	lines := strings.Split(after, "\n")
	var added []string
	for _, p := range pa {
		k := reDigits.ReplaceAllString(p.Msg, "#")
		if had[k] > 0 {
			had[k]--
			continue
		}
		s := p.Msg
		if p.Line >= 1 && p.Line <= len(lines) {
			s += "\n  > " + strings.TrimSpace(lines[p.Line-1])
		}
		added = append(added, s)
	}
	if len(added) > 0 {
		return "", &EditError{Probs: added}
	}
	return after, nil
}
