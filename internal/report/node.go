package report

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
)

// The report (named parts, see parse.go) is read into a tree of nodes.

type Kind int

const (
	KindTitle    Kind = iota // Title / # 題
	KindSection              // Section / ## 見出し
	KindTodo                 // Item state=todo
	KindDone                 // Item state=done
	KindDoing                // Item state=doing
	KindQuestion             // Ask
	KindChoice               // Option
	KindPlain                // "- " list line (text)
	KindDoor                 // Door
	KindDetails              // Fold / <details>
	KindPara                 // paragraph
	KindCode                 // Code / ```
	KindNotice               // Notice: fixed at the top of the screen
)

type Node struct {
	Kind   Kind
	Text   string // inline Markdown (code spans, links, bold)
	ID     string
	Label  string // Option key: "a"
	Status string // short word on the right end
	Reason string // note: why, shown when opened
	Wait   string // Item: "you" when it cannot move on without the person
	Look   string // Item / Door / Fold (/ Ask): "y" when the AI wants it read
	Quiet  bool   // Section / Fold: quiet="y", nothing in it asks for the person
	// At is when the AI put up a Notice (local time; zero when not given).
	// Not part of what the line is: it never shows a hidden notice again.
	At    time.Time
	Path  string // Door: a file path, as written
	URL   string // Door: its URL (check refuses one that does not open: Opens)
	Lang  string // Code language (a diff or a shell is colored)
	Code  []string
	Body  []*Node // shown when an item is opened: paragraphs, list lines, code
	Kids  []*Node // Section / Fold contents, Ask options
	line  int     // 1-based line in the file where the part starts
	end   int     // 1-based line where the part ends (its closing tag; line when on one line)
	Depth int     // indentation level: Fold contents and Ask options are nested
	Key   string  // cursor identity: the id, or "fold:<n>" for a Fold
	// A list line (KindPlain): num is its number as written ("1.") when it is
	// numbered, level its nesting (0-2), subs the lines nested under it.
	// Nested lines are read only: the cursor never stops at them.
	Num   string
	Level int
	Subs  []*Node
	Head  bool // KindPara: a line of only **…**, a small heading
	Gap   bool // a blank line came before it in the text
	// Up is the part n is in (a Section, Fold or Ask for what it holds;
	// the line whose Body or Subs it is in), nil at the top. Inner says it
	// is in a Body or Subs: what an opened line shows, or a nested list
	// line.
	Up    *Node
	Inner bool
	// nth is which line n is among the lines of text with the same target
	// (the same text in the same row), 1 for the first: see Target.
	nth int
	// Wrap is the <Look> a line of text (a paragraph, a list line, code)
	// is in, nil when none.
	Wrap *Look
}

// Look is lines of text the AI wrapped in <Look>...</Look>: what it wants
// the person to look at in a line (what it changed in an answer, say).
// Unread as one, until the person reads it; read, it shows nothing.
type Look struct {
	// Lines is the lines it wraps, in the order of the report (list lines
	// nested under one of them too, when they are in it).
	Lines []*Node
	// Row is the part whose row the Look is in (an Item, a Fold, a Door:
	// as Anchor), nil when none.
	Row *Node
	// Key is what it says, for "unread": the target of its row, and all
	// its lines (a second Look saying the same in the same row: "#2").
	Key string
	// StartLine and EndLine are the 1-based source lines of the two tags.
	StartLine, EndLine int
}

// lookKeys sets the Row and Key of every Look in the report.
func lookKeys(nodes []*Node) {
	seen := map[string]int{}
	for _, l := range Looks(nodes) {
		l.Row = anchorRow(l.Lines[0])
		target := ""
		if l.Row != nil {
			target = Target(l.Row)
		}
		var b strings.Builder
		for _, n := range l.Lines {
			b.WriteString("\n" + lineKey(n))
		}
		k := target + b.String()
		seen[k]++
		pre := "Look|"
		if seen[k] > 1 {
			pre = fmt.Sprintf("Look#%d|", seen[k])
		}
		l.Key = pre + k
	}
}

// Looks is every <Look> in nodes (with lines), in the order of the
// report.
func Looks(nodes []*Node) []*Look {
	var out []*Look
	seen := map[*Look]bool{}
	WalkDeep(nodes, func(n *Node) {
		if l := n.Wrap; l != nil && !seen[l] {
			seen[l] = true
			out = append(out, l)
		}
	})
	return out
}

// LooksIn is the Looks whose row is n (Look.Row), in order.
func LooksIn(n *Node) []*Look {
	var out []*Look
	for _, l := range Looks([]*Node{n}) {
		if l.Row == n {
			out = append(out, l)
		}
	}
	return out
}

func (n *Node) item() bool {
	return n.Kind == KindTodo || n.Kind == KindDone || n.Kind == KindDoing
}

// Part is the kind of part, with an Item's states counted as one.
func (n *Node) Part() string {
	switch {
	case n.item():
		return "Item"
	case n.Kind == KindQuestion:
		return "Ask"
	case n.Kind == KindDoor:
		return "Door"
	case n.Kind == KindDetails:
		return "Fold"
	case n.Kind == KindNotice:
		return "Notice"
	}
	return fmt.Sprint(n.Kind)
}

// Title is the line's text as the person reads it (a code block's: its
// first line that is not blank).
func (n *Node) Title() string {
	if n.Kind == KindCode && n.Text == "" {
		return codeHead(n.Code)
	}
	return PlainOf(n.Text)
}

// codeHead is the first line of code that is not blank, trimmed.
func codeHead(code []string) string {
	for _, l := range code {
		if t := strings.TrimSpace(l); t != "" {
			return t
		}
	}
	return ""
}

// Row says whether n is a row: a Fold, a part with an id, or a plain "- "
// line of the report itself (not numbered, not in a body, not nested).
// The other lines the cursor stops at (Line) are text: a comment can
// point at them, nothing else acts on them.
func Row(n *Node) bool {
	return n.Kind == KindDetails || n.ID != "" || (n.Kind == KindPlain && n.Num == "" && !n.Inner)
}

// Line says whether n is a line of text the cursor stops at that is not
// a Row: the title, a heading, a paragraph, a code block, a list line
// (numbered, nested, or in an opened line's body). Not an Ask's option
// (that is part of its Ask's row).
func Line(n *Node) bool {
	if Row(n) {
		return false
	}
	switch n.Kind {
	case KindTitle, KindSection, KindPara, KindCode, KindPlain:
		return true
	}
	return false
}

// Sig is the line as the person saw it when reacting. If the AI rewrites the
// line (its text, state, status or note, a Door's target, or the options of
// an Ask), an
// earlier reaction no longer applies and is not shown.
func (n *Node) Sig() string {
	s := fmt.Sprintf("%d|%s|%s|%s|%s%s", n.Kind, n.Text, n.Status, n.Reason, n.Path, n.URL)
	if n.Kind == KindQuestion {
		for _, c := range n.Kids {
			s += "|" + c.Label + "=" + c.Text
		}
	}
	return s
}

// Choice returns the option of an Ask with the given key.
func (n *Node) Choice(label string) *Node {
	for _, c := range n.Kids {
		if c.Kind == KindChoice && c.Label == label {
			return c
		}
	}
	return nil
}

// assignKeys sets the cursor key: the id for parts that have one, and for a
// Fold without an id, its order among such folds. A Fold's title is not in
// its key, so retitling it ("Done (2)" -> "Done (3)") keeps it open.
// Every node gets a unique key, so tracking never mixes two lines up.
//
// A plain "- " line is keyed by its text (and which one it is among lines
// with the same text), so the cursor stays on it when lines are added above
// and leaves it when its text changes.
//
// The other lines of text (Line) are keyed the same way, by a letter for
// their kind (t title, h heading, p paragraph, c code, - list), and those
// in a Body or Subs under the key of the line they are in.
func assignKeys(nodes []*Node) {
	nf := 0
	plain := map[string]int{}
	var inner func(up *Node, ns []*Node)
	inner = func(up *Node, ns []*Node) {
		seen := map[string]int{}
		for _, n := range ns {
			n.Up, n.Inner = up, true
			k := lineKey(n)
			seen[k]++
			n.Key = fmt.Sprintf("%s/%s%d:%s", up.Key, k[:1], seen[k], k[1:])
			inner(n, n.Subs)
		}
	}
	var rec func(up *Node, ns []*Node)
	rec = func(up *Node, ns []*Node) {
		for _, n := range ns {
			n.Up = up
			switch {
			case n.ID != "":
				n.Key = n.ID
			case n.Kind == KindDetails:
				nf++
				n.Key = fmt.Sprintf("fold:%d", nf)
			case n.Kind == KindPlain && n.Num == "":
				plain[n.Text]++
				n.Key = fmt.Sprintf("-%d:%s", plain[n.Text], n.Text)
			case Line(n):
				k := lineKey(n)
				plain[k]++
				n.Key = fmt.Sprintf("%s%d:%s", k[:1], plain[k], k[1:])
			}
			rec(n, n.Kids)
			inner(n, n.Body)
			inner(n, n.Subs)
		}
	}
	rec(nil, nodes)
	// Lines of text with the same text in the same row: each its own
	// target (Target), counted in the order they are drawn.
	seen := map[string]int{}
	WalkDeep(nodes, func(n *Node) {
		if Line(n) || n.Kind == KindPlain {
			n.nth = 0
			t := Target(n)
			seen[t]++
			n.nth = seen[t]
		}
	})
}

// lineKey is a line of text's kind letter and what it says, for its key.
func lineKey(n *Node) string {
	switch n.Kind {
	case KindTitle:
		return "t" + n.Text
	case KindSection:
		return "h" + n.Text
	case KindCode:
		return "c" + strings.Join(n.Code, "\n")
	case KindPlain:
		if n.Num != "" {
			return "n" + n.Num + " " + n.Text
		}
		return "-" + n.Text
	}
	return "p" + n.Text
}

// HideKey is what a line says, for hiding it: the person hides the line as
// it is now, and when the AI changes it, it is a new line and shows again.
// "" for lines that cannot be hidden.
//
//	plain line      its text (two lines with the same text hide together)
//	content line    the id of its Item (or Notice), then as a plain line
//	Item Ask Door   kind, id, title, state, status (and re, when given)
//	Notice          kind, id, text
//	Fold            kind, and its id or title
//
// A content line is a first-level "- " line of an Item's (or a Notice's)
// contents: hidden with the lines nested under it, as a plain line is. Its
// key starts as the target of a line of text in that part does ("Line|",
// the part's id, a newline), so the same text in another Item, or directly
// in a Section, is another line (a match of text there is a coincidence).
func HideKey(n *Node) string {
	switch {
	case n.Kind == KindPlain && Row(n):
		return "-|" + n.Text + subsText(n.Subs)
	case ContentLine(n):
		return lineTarget + n.Up.ID + "\n-|" + n.Text + subsText(n.Subs)
	case n.Kind == KindPlain:
		return "" // numbered, nested or in a body: not hidden on its own
	case n.item() || n.Kind == KindQuestion || n.Kind == KindDoor || n.Kind == KindNotice:
		if n.ID == "" {
			return ""
		}
		return strings.Join([]string{n.Part(), n.ID, n.Text, n.state(), n.Status}, "|")
	case n.Kind == KindDetails:
		if n.ID != "" {
			return "Fold|id=" + n.ID
		}
		return "Fold|title=" + n.Text
	}
	return ""
}

// ContentLine says whether n is a first-level "- " line of the contents
// of an Item or a Notice (one with an id): not numbered, not nested.
// Unlike a plain line of a Section it is a line of text (Line), but it can
// be hidden (HideKey).
func ContentLine(n *Node) bool {
	return n.Kind == KindPlain && n.Num == "" && n.Inner && n.Up != nil && n.Up.ID != "" &&
		(n.Up.item() || n.Up.Kind == KindNotice) && slices.Contains(n.Up.Body, n)
}

// HideIn is, for the key of a hidden content line (HideKey), the id of the
// Item or Notice it is in; ok false for any other key.
func HideIn(key string) (id string, ok bool) {
	rest, ok := strings.CutPrefix(key, lineTarget)
	if !ok {
		return "", false
	}
	id, line, ok := strings.Cut(rest, "\n")
	if !ok || !strings.HasPrefix(line, "-|") {
		return "", false
	}
	return id, true
}

// subsText is the nested lines under a list line, for its keys ("" when
// there are none, so keys of lines without nesting stay as they were).
func subsText(ns []*Node) string {
	s := ""
	for _, n := range ns {
		s += "\n" + strings.Repeat("  ", n.Level) + n.Num + "-" + n.Text + subsText(n.Subs)
	}
	return s
}

// state is an Item's state attribute, "" for other parts.
func (n *Node) state() string {
	switch n.Kind {
	case KindTodo:
		return "todo"
	case KindDoing:
		return "doing"
	case KindDone:
		return "done"
	}
	return ""
}

// WalkAll visits every node, opened or not.
func WalkAll(ns []*Node, f func(*Node)) {
	for _, n := range ns {
		f(n)
		WalkAll(n.Kids, f)
	}
}

// WalkDeep visits every node, opened or not, and the lines in their
// bodies and nested under list lines too.
func WalkDeep(ns []*Node, f func(*Node)) {
	for _, n := range ns {
		f(n)
		WalkDeep(n.Kids, f)
		WalkDeep(n.Body, f)
		WalkDeep(n.Subs, f)
	}
}

// ByID finds the node with the given target (see Target).
func ByID(ns []*Node, id string) *Node {
	var found *Node
	WalkDeep(ns, func(n *Node) {
		if found == nil && id != "" && Target(n) == id {
			found = n
		}
	})
	return found
}

// foldTarget starts the target of a Fold without an id.
const foldTarget = "Fold|title="

// Target is what reactions and comments on n are recorded against: its id,
// or for a Fold without one, its title (as hiding goes by: see HideKey),
// which can never be an id. A line of text (Line, and a "- " line) is
// recorded by the row it is in and what it says: "Line|", the target of
// the nearest row around it ("" for none), a newline, its text (a code
// block's first line). A second line with the same text in the same row
// is "Line#2|…", a third "Line#3|…", and so on. "" when n takes none.
func Target(n *Node) string {
	switch {
	case n.ID != "":
		return n.ID
	case n.Kind == KindDetails:
		return foldTarget + n.Text
	case Line(n) || n.Kind == KindPlain:
		text := n.Text
		if n.Kind == KindCode {
			text = codeHead(n.Code)
		}
		pre := lineTarget
		if n.nth > 1 {
			pre = fmt.Sprintf("Line#%d|", n.nth)
		}
		return pre + Anchor(n) + "\n" + text
	}
	return ""
}

// lineTarget starts the target of a line of text (Line).
const lineTarget = "Line|"

// Anchor is the target of the nearest row around n that is a part (an
// Item, Ask, Notice, Door or Fold; "" for none).
func Anchor(n *Node) string {
	if u := anchorRow(n); u != nil {
		return Target(u)
	}
	return ""
}

// anchorRow is the nearest row around n that is a part (nil for none).
func anchorRow(n *Node) *Node {
	for u := n.Up; u != nil; u = u.Up {
		if Row(u) && u.Kind != KindPlain {
			return u
		}
	}
	return nil
}

// LineOf is, for the target of a line of text, the target of the row it
// is in ("" for none), its text, and which line it is among those with the
// same text in that row (1 for the first); ok false when target is not one.
func LineOf(target string) (anchor, text string, nth int, ok bool) {
	rest, ok := strings.CutPrefix(target, lineTarget)
	nth = 1
	if !ok {
		head, tail, found := strings.Cut(target, "|")
		num, isLine := strings.CutPrefix(head, "Line#")
		if !found || !isLine {
			return "", "", 0, false
		}
		if _, err := fmt.Sscanf(num, "%d", &nth); err != nil || nth < 2 || fmt.Sprint(nth) != num {
			return "", "", 0, false
		}
		rest = tail
	}
	anchor, text, _ = strings.Cut(rest, "\n")
	return anchor, text, nth, true
}

// FoldTitle is the title in the target of a Fold without an id, and
// whether target is one.
func FoldTitle(target string) (string, bool) {
	return strings.CutPrefix(target, foldTarget)
}

// joinLines joins two source lines of a paragraph: with a space between
// words, with nothing between Japanese (or other wide) characters.
func joinLines(a, b string) string {
	if a == "" {
		return b
	}
	ra, rb := []rune(a), []rune(b)
	if len(ra) > 0 && len(rb) > 0 && (wide(ra[len(ra)-1]) || wide(rb[0])) {
		return a + b
	}
	return a + " " + b
}

// wide says whether r takes two terminal cells: CJK, kana, full-width
// forms and emoji (the same ranges as the viewer's runeWidth).
func wide(r rune) bool {
	switch {
	case r >= 0x1100 && r <= 0x115f, r >= 0x2e80 && r <= 0xa4cf, r >= 0xac00 && r <= 0xd7a3,
		r >= 0xf900 && r <= 0xfaff, r >= 0xfe30 && r <= 0xfe4f, r >= 0xff00 && r <= 0xff60,
		r >= 0xffe0 && r <= 0xffe6, r >= 0x1f300 && r <= 0x1faff, r >= 0x20000 && r <= 0x3fffd:
		return true
	}
	return false
}

// PlainOf is the displayed text, also used in titles sent to the AI.
func PlainOf(s string) string {
	var out strings.Builder
	for _, piece := range Pieces(s) {
		out.WriteString(piece.Text)
	}
	return out.String()
}

// setDepth indents the contents of folds and the options of asks; the
// contents of a section stay at its level.
func setDepth(ns []*Node, depth int) {
	for _, n := range ns {
		n.Depth = depth
		switch n.Kind {
		case KindSection:
			setDepth(n.Kids, depth)
		default:
			setDepth(n.Kids, depth+1)
		}
	}
}

// Jump is an inline jump to a row of the report: [Text](#Target).
type Jump struct{ Text, Target string }

// Jumps is the jumps in text, in display order.
func Jumps(text string) []Jump {
	var out []Jump
	for _, p := range Pieces(text) {
		if id, ok := strings.CutPrefix(p.URL, "#"); p.Kind == PieceLink && ok {
			out = append(out, Jump{p.Text, id})
		}
	}
	return out
}

// ReInline finds inline Markdown in text: a code span (group 1), a link
// (title 2, URL 3), **bold** (4) or a bare URL (5: scheme://…, ASCII
// only; Pieces trims its end), the first that starts there. The screens
// draw by it (page.Spans, through Pieces) and check reads links by it, so
// both see the same links.
var ReInline = regexp.MustCompile("`([^`]+)`|\\[([^\\]]+)\\]\\(([^)]*)\\)|\\*\\*([^*]+)\\*\\*|\\b([A-Za-z][A-Za-z0-9+.-]*://[A-Za-z0-9\\-._~:/?#\\[\\]@!$&'()*+,;=%]+)|" + markTagPattern)

// PieceKind is what a Piece of inline text is.
type PieceKind int

const (
	PiecePlain PieceKind = iota
	PieceCode
	PieceLink // [Text](URL)
	PieceBold
	PieceBare // a bare URL that opens: Text and URL are the URL
	PieceKey
	PieceOK
	PieceWarn
	PieceBad
	PieceQuiet
	PieceInvalid  // literal source for a mark that check warns about
	pieceUnclosed // a dangling opener ends at the physical line boundary
)

// Piece is a run of inline text: plain, a code span, a link, **bold**, or
// a bare URL.
type Piece struct {
	Kind      PieceKind
	Text, URL string
}

// Pieces is text as inline Markdown, in order. A bare URL (scheme://…,
// the scheme as Scheme reads it) is a link only when it opens (Opens);
// one that does not stays text (not an error: the AI may not have meant
// a link). Its end is BareURL's.
func Pieces(text string) []Piece {
	return scanInline(text, nil)
}

// inspect receives each authored token at its source offset, before plain
// runs are joined. Diagnostics and rendering therefore agree on its extent.
func scanInline(text string, inspect func(int, Piece)) []Piece {
	var out []Piece
	plain := func(t string) {
		if t == "" {
			return
		}
		if k := len(out); k > 0 && out[k-1].Kind == PiecePlain {
			out[k-1].Text += t
			return
		}
		out = append(out, Piece{Kind: PiecePlain, Text: t})
	}
	s := text
	for {
		m := ReInline.FindStringSubmatchIndex(s)
		if m == nil {
			plain(s)
			return out
		}
		plain(s[:m[0]])
		start, end := m[0], m[1]
		var p Piece
		switch {
		case m[2] >= 0:
			p = Piece{Kind: PieceCode, Text: s[m[2]:m[3]]}
		case m[4] >= 0:
			p = Piece{Kind: PieceLink, Text: s[m[4]:m[5]], URL: s[m[6]:m[7]]}
		case m[8] >= 0:
			p = Piece{Kind: PieceBold, Text: s[m[8]:m[9]]}
		case m[10] >= 0:
			u := BareURL(cutBare(s[m[10]:m[11]], s[m[10]:]))
			p = Piece{Kind: PiecePlain, Text: u}
			if Opens(u) && !strings.HasSuffix(u, "://") && !glued(Scheme(u)) {
				p = Piece{Kind: PieceBare, Text: u, URL: u}
			}
			end = start + len(u)
		default:
			var size int
			p, size = readMark(s[start:], end-start)
			end = start + size
		}
		if p.Kind == PieceBold || p.Kind == PieceLink {
			labelStart := m[4]
			if p.Kind == PieceBold {
				labelStart = m[8]
			}
			if kind, stop := overlappingMark(s, labelStart, p.Text, end); kind != PiecePlain {
				end = stop
				p = Piece{Kind: kind, Text: s[start:end]}
			}
		}
		if inspect != nil {
			inspect(len(text)-len(s)+start, p)
		}
		if p.Kind == pieceUnclosed {
			p.Kind = PieceInvalid
		}
		if p.Kind == PiecePlain {
			plain(p.Text)
		} else {
			out = append(out, p)
		}
		s = s[end:]
	}
}

// reLinkHead is the head of a [title](url) link.
var reLinkHead = regexp.MustCompile(`^\[[^\]]+\]\(`)

// cutBare ends a bare URL u (rest: the text from where it starts) before
// what is not its: a ** (bold starts or ends there), and a [ that starts
// a [title](url) link (it is read as a link of its own, so check sees its
// URL).
func cutBare(u, rest string) string {
	if i := strings.Index(u, "**"); i >= 0 {
		u = u[:i]
	}
	for i := 0; i < len(u); i++ {
		if u[i] == '[' && reLinkHead.MatchString(rest[i:]) {
			return u[:i]
		}
	}
	return u
}

// glued says whether a bare URL's scheme is a word glued to an http(s)
// URL (Xhttps://…): letters before http are not a scheme someone wrote,
// so it is text.
func glued(scheme string) bool {
	return scheme != "http" && scheme != "https" && (strings.HasSuffix(scheme, "http") || strings.HasSuffix(scheme, "https"))
}

// BareURL is where a bare URL u (as ReInline found it) ends: punctuation
// that ends a sentence (. , : ; ! ? ' *) is not the URL's, nor a ) or ]
// it did not open.
func BareURL(u string) string {
	for u != "" {
		c := u[len(u)-1]
		switch {
		case strings.IndexByte(".,:;!?'*", c) >= 0:
		case c == ')' && strings.Count(u, "(") < strings.Count(u, ")"):
		case c == ']' && strings.Count(u, "[") < strings.Count(u, "]"):
		default:
			return u
		}
		u = u[:len(u)-1]
	}
	return u
}

// LinkURLs is the URLs of the inline links in text ([title](url)), in
// order; jumps (#id) too. Bare URLs are not: check does not look at
// them.
func LinkURLs(text string) []string {
	var out []string
	for _, p := range Pieces(text) {
		if p.Kind == PieceLink {
			out = append(out, p.URL)
		}
	}
	return out
}

// InlineLink is an inline link of text: [Text](URL), a jump (#id) or
// a link out (a bare URL is one too, its URL its text).
type InlineLink struct{ Text, URL string }

// InlineLinks is the inline links in text, in order, read as the screens
// draw them (Pieces: none inside a code span or **bold**).
func InlineLinks(text string) []InlineLink {
	var out []InlineLink
	for _, p := range Pieces(text) {
		if p.Kind == PieceLink || p.Kind == PieceBare {
			out = append(out, InlineLink{Text: p.Text, URL: p.URL})
		}
	}
	return out
}

// reScheme is a URL's scheme (RFC 3986), and the ":" after it.
var reScheme = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9+.-]*):`)

// shutSchemes are the schemes a link may not open: they run code in the
// page (javascript, vbscript, data, blob, filesystem), read the person's
// files (file) or open the browser's own pages (about). Every other scheme
// may: http(s) in the browser, an app's own (myapp://…) by the app it
// names.
var shutSchemes = map[string]bool{"javascript": true, "data": true, "vbscript": true, "file": true, "blob": true, "filesystem": true, "about": true}

// Scheme is url's scheme in lower case ("" when it has none).
func Scheme(url string) string {
	m := reScheme.FindStringSubmatch(url)
	if m == nil {
		return ""
	}
	return strings.ToLower(m[1])
}

// Opens says whether a link to url may be opened (SPEC-format.md: 開ける
// リンク): it has a scheme, and not one of shutSchemes. The one rule the
// terminal, the browser and check go by.
func Opens(url string) bool {
	s := Scheme(url)
	return s != "" && !shutSchemes[s]
}

// Unclean says whether url has a space or a control character in it: the
// terminal could not put it in OSC 8 as written (it drops them), so check
// refuses it and the screens never see two versions of one URL.
func Unclean(url string) bool {
	return strings.ContainsFunc(url, func(r rune) bool { return r <= 0x20 || r == 0x7f || unicode.IsSpace(r) || unicode.IsControl(r) })
}

// IsWeb says whether url is an http(s) URL (one the browser opens in a
// new tab).
func IsWeb(url string) bool {
	s := Scheme(url)
	return s == "http" || s == "https"
}
