package page

import (
	"strconv"
	"strings"
	"time"

	"github.com/qawatake/pitboard/internal/board"
	"github.com/qawatake/pitboard/internal/report"
)

// Page is everything a screen shows, built from the report and the record
// as they are now. A screen adds only its own state (what is open, where
// the cursor is) and its look.
type Page struct {
	// Message is what to show in place of the report, when there is none
	// to show (no session, no report yet, an empty one): MsgNoSession,
	// MsgNoSuchSession, MsgNoReport, MsgEmpty. A screen that knows there
	// is no .pitboard/ at all says MsgNoBoard instead of MsgNoSession.
	Message string
	Err     string // the report could not be read: "読めませんでした: " + this
	ReadErr string // the last read failed (a bug); what was read before is shown
	// Fixing is MsgFixing while report.md has problems and the last version
	// without any is shown (Report.Fixing); "" otherwise. A quiet line.
	Fixing string `json:",omitempty"`
	// Problems are the report's format errors, as shown under MsgProblems
	// (+ MsgPartial when Partial: some of it could not be shown).
	Problems []string `json:",omitempty"`
	Partial  bool     `json:",omitempty"`
	// ProblemHead is the heading over Problems (MsgProblems, + MsgPartial).
	ProblemHead string `json:",omitempty"`

	Notices []*Thing // shown above the page, in their order
	Things  []*Thing // the page, in order (notices left out)

	Waiting    int  // lines waiting for the person's reaction (反応待ち)
	Unread     int  // lines unread, not waiting (未読)
	Unsent     int  // what the person has not sent (未送信)
	SentUnread int  // what was sent and the AI has not read (送信済)
	AIWaiting  bool // a 'pitboard wait' is waiting (AI 待機中)
	Hidden     int  // lines hidden (隠した行 N)
	CanWrite   bool // the person's actions can be recorded
	CanUndo    bool // there is something to take back
	CanSend    bool // there is something to send
	// Jumps are the places g goes straight to (Board.Jumps: notices,
	// Sections, top-level Folds, marked lines), in order.
	Jumps []Place
	// Next is the lines "next marked line" walks through, in the order of
	// the page (see Board.Lines): those with a mark or waiting on the
	// person.
	Next []Next
	// Summary is the counts at the top right, in order (Board.Summary).
	Summary []Word
	// Comments are all the person's comments, in the order a list of
	// them shows them (Board.Pending).
	Comments []*Comment
}

// Kind is the kind of a Thing.
type Kind int

const (
	KindNotice  Kind = iota
	KindTitle        // the page title
	KindSection      // a heading and what it holds
	KindItem
	KindAsk
	KindOption // an Ask's option
	KindDoor
	KindFold
	KindPara // a paragraph (Head: a small heading)
	KindList // a list line ("- " or numbered; Subs nested under it)
	KindCode
)

// Style is how a Span of inline text looks.
type Style int

const (
	StylePlain Style = iota
	StyleBold
	StyleCode
	StyleLink // URL is where it goes
	StyleKey
	StyleMark
)

// Span is a run of inline text in one style. Text may hold "\n" where the
// AI asked for a line break.
type Span struct {
	Text    string
	Style   Style
	Color   string `json:",omitempty"`
	Literal bool   `json:",omitempty"` // preserve authored spacing in rejected markup
	URL     string
	// Target is, on a jump ([text](#id) to a row in the report), the
	// row's id (URL is then ""); Num the digit g follows it with, on the
	// line's own links (0: none). A link to a row no longer there is plain.
	Target string `json:",omitempty"`
	Num    int    `json:",omitempty"`
	// Opens is how a screen opens URL (OpensOf; "" it does not).
	Opens Opens `json:",omitempty"`
}

// Opens is how a link to a URL opens, decided here (report.Opens) so that
// no screen judges a scheme itself.
type Opens string

const (
	OpensTab Opens = "tab" // http(s): the browser opens it in a new tab
	OpensApp Opens = "app" // another scheme: handed to the OS (in the browser, the same tab)
)

// opensNames is every Opens (Enums).
var opensNames = []string{string(OpensTab), string(OpensApp)}

// OpensOf is how a link to url opens ("" it does not: no scheme, or one
// that cannot be opened).
func OpensOf(url string) Opens {
	switch {
	case !report.Opens(url):
		return ""
	case report.IsWeb(url):
		return OpensTab
	default:
		return OpensApp
	}
}

// Thing is one line of the page (and what it holds).
type Thing struct {
	Kind Kind
	Node *report.Node `json:"-"` // what it was built from
	// Key says which line it is (the cursor follows it); Target is what
	// reactions and comments on it are recorded against ("" when none).
	Key    string `json:",omitempty"`
	Target string `json:",omitempty"`
	Title  []Span `json:",omitempty"` // the line (a paragraph's or list line's text too)
	// Stop: a row (report.Row) the person can point at, and act on with
	// the keys of its kind. Line: a line of text (report.Line) the person
	// can point at too; only a comment acts on it (Actions.Comment), shown
	// at its right end (Right). Seen, Token, Actions and Right are set on
	// both.
	Stop    bool    `json:",omitempty"`
	Line    bool    `json:",omitempty"`
	CanOpen bool    `json:",omitempty"`
	Actions Actions `json:",omitzero"`
	Mark    Mark    `json:",omitempty"`
	// Bar: a line of an unread Look after its first (Board.LookBar): a
	// bar (│) in the mark's column instead of the ●, so the person sees
	// how far the Look goes.
	Bar bool `json:",omitempty"`
	// Sign is the mark at the head of the line (SignOf), closed and open.
	Sign     string `json:",omitempty"`
	OpenSign string `json:",omitempty"`
	// You: an Item with wait="you" (it cannot move on until the person
	// does something). Not a mark, but a place to be taken to.
	You    bool `json:",omitempty"`
	Hidden bool `json:",omitempty"` // hidden by the person (shown only with showHidden)
	Seen   Seen `json:"-"`          // what an action on it must carry
	// Token stands for Seen (Seen.Token): a screen that cannot keep Seen
	// itself carries this instead.
	Token string `json:",omitempty"`
	// Open says whether it starts open (StartsOpen).
	Open      bool      `json:",omitempty"`
	Right     Right     `json:",omitzero"`
	State     string    `json:",omitempty"` // an Item's: todo, doing, done
	NoteSpans []Span    `json:",omitempty"` // a marked note as drawn in the open body
	Note      string    `json:",omitempty"` // an Item's note: why its status (shown when opened)
	Path      string    `json:",omitempty"` // a Door's file path, as written
	URL       string    `json:",omitempty"` // a Door's URL
	Opens     Opens     `json:",omitempty"` // how a Door's URL opens (OpensOf)
	At        time.Time `json:",omitzero"`  // a Notice's: when the AI put it up
	// Comments are the comments written on it: those the AI is not done
	// with, oldest first, then those done (Finished), oldest first. Under
	// the line the done ones fold into one line, DoneFold (all of them
	// are on the comments screen).
	Comments []*Comment `json:",omitempty"`
	// DoneFold is that one line's words (DoneFoldWord): "" when no comment
	// on it is done.
	DoneFold string `json:",omitempty"`
	// Body is what opening an Item or Notice shows (paragraphs, list
	// lines, code); Kids what a Section or Fold holds, or an Ask's
	// options; Subs the lines nested under a list line.
	Body      []*Thing `json:",omitempty"`
	Kids      []*Thing `json:",omitempty"`
	Subs      []*Thing `json:",omitempty"`
	OptionKey string   `json:",omitempty"` // an Option's key
	Chosen    bool     `json:",omitempty"` // an Option the person chose
	Num       string   `json:",omitempty"` // a numbered list line's number as written ("1.")
	Level     int      `json:",omitempty"` // a list line's nesting (0-2)
	Head      bool     `json:",omitempty"` // a paragraph that is a small heading
	// HeadWord is, on a list line or paragraph written "**head**: body"
	// (HeadWord), its head; Title is then the body. A screen draws it
	// run-in or as a definition (see lists.go).
	HeadWord string   `json:",omitempty"`
	Gap      bool     `json:",omitempty"` // a blank line came before it
	Lang     string   `json:",omitempty"` // Code: its language (a diff or a shell is colored)
	Code     []string `json:",omitempty"` // Code: its lines
	// CodeLines is Code as runs of code colors, when its language is
	// colored that way (see CodeLines; not a diff).
	CodeLines [][]CodeSpan `json:",omitempty"`
	// CodeBase is the code color all of Code is drawn in ("": it has
	// colors of its own, a shell or a diff). See CodeBase.
	CodeBase string `json:",omitempty"`
	Depth    int    `json:",omitempty"` // how deep in Folds (and Asks, for options)
	// None is what a Section that holds nothing shows, faint, under its
	// heading (MsgNone; "" otherwise). See EmptySection.
	None string `json:",omitempty"`
	// Links are a stop's jumps, in order (see LinksOf).
	Links []Link `json:",omitempty"`
	// Codes is the code y copies on it, in order (CodesOf; Inner ones only
	// while it is open: ShownCodes).
	Codes []Code `json:",omitempty"`
	// Row is, on a line of a row's text (an Item's contents, a Fold's own
	// text, an Ask's option), that row's Key (LinkRow): g numbers the
	// row's links with the cursor on the line too.
	Row string `json:",omitempty"`
	// Dest is where the line goes, shown at the left of the bar while the
	// cursor is on it (DestOf; nil none).
	Dest *Dest `json:",omitempty"`
}

// firstStop is the key of the line going to t goes to: t's, or the first
// a Section holds ("" none).
func firstStop(t *Thing) string {
	if t.Stop {
		return t.Key
	}
	for _, k := range t.Kids {
		if f := firstStop(k); f != "" {
			return f
		}
	}
	return ""
}

// Place is one of Board.Jumps as a page shows it: the line its letter
// goes at (Key: a notice's, a Section's heading, a Fold's, a marked
// line's), the letter (Letter, JumpLetter; "" past MaxJumps: g cannot go
// there), its title, and the line the cursor goes to (To: a Section's
// first stop, "" when it has none). A marked line (Line) is gone to as
// space goes: what is around it opened (Open, outermost first), the line
// brought into view (not scrolled to the top).
type Place struct {
	ClosedOnly bool `json:",omitempty"` // a parent with a mark from inside (see Jump)
	Key        string
	Letter     string `json:",omitempty"`
	Title      string
	To         string   `json:",omitempty"`
	Line       bool     `json:",omitempty"`
	Open       []string `json:",omitempty"`
}

// Comment is one of the person's comments, as shown.
type Comment struct {
	N         int
	Text      string // may hold "[Image #N]"
	Target    string // the line it was written on ("" for none)
	GoRefusal string `json:",omitempty"` // why this comment cannot go to its line
	// About is that line's title (see Board.About).
	About string
	// TitleThen is the line's title when it was written, if it is not
	// what the line says now ("" otherwise).
	TitleThen   string
	Word        Word   // its status in one word
	Settled     string // what the AI wrote on it ("" none), after SettledHead
	SettledHead string
	Note        string // when the AI has written nothing: how far it got
	Finished    bool   // the AI is done with it
	Images      []int  // the images it holds ([Image #N])
	// Answers is the rows the AI wrote for it (Board.Answers): jumps
	// under what it wrote.
	Answers []Answer `json:",omitempty"`
}

// Page builds the page as it is now. showHidden keeps the lines the person
// hid (with Hidden set) instead of leaving them out.
func (b *Board) Page(showHidden bool) *Page {
	p := &Page{
		Unsent: b.Unsent, SentUnread: b.Unread, AIWaiting: b.Waiter,
		CanWrite: b.CanWrite(), CanUndo: b.CanWrite() && len(b.Hist) > 0,
	}
	p.CanSend = p.CanWrite && p.Unsent > 0
	r := b.Report
	switch {
	case b.Store == nil:
		p.Message = MsgNoSession
		return p
	case b.NoSession:
		p.Message = MsgNoSuchSession(b.Store.Session)
		return p
	}
	// Whose turn it is shows whatever the report is (missing, empty).
	p.Summary = b.Summary(showHidden)
	if r.Missing {
		p.Message = MsgNoReport
		if b.AwaitingRequest() {
			p.Message = "コメントに最初の依頼を書いて送信できます"
		}
		return p
	}
	p.Err, p.ReadErr = r.Err, r.ReadErr
	if r.Fixing {
		p.Fixing = MsgFixing
	}
	if r.Err == "" && r.ReadErr == "" && len(r.Nodes) == 0 && len(r.Probs) == 0 {
		p.Message = MsgEmpty
		return p
	}
	for _, pr := range r.Probs {
		p.Problems = append(p.Problems, ProblemLine(pr))
	}
	p.Partial = report.Partial(r.Probs)
	if len(p.Problems) > 0 {
		p.ProblemHead = MsgProblems
		if p.Partial {
			p.ProblemHead += MsgPartial
		}
	}
	p.Waiting, p.Unread = b.Counts(showHidden)
	p.Hidden = b.HiddenCount()
	comments := map[int]*Comment{}
	for _, t := range b.Pending() {
		c := b.comment(t)
		c.GoRefusal = b.CommentGoRefusal(t, showHidden)
		comments[t.N] = c
		p.Comments = append(p.Comments, c)
	}
	byNode := map[*report.Node]*Thing{}
	var build func(ns []*report.Node) []*Thing
	build = func(ns []*report.Node) []*Thing {
		var out []*Thing
		for _, n := range ns {
			if !showHidden && (b.IsHidden(n) || (n.Kind == report.KindSection && b.allHidden(n.Kids))) {
				continue
			}
			t := b.thing(n, comments, showHidden)
			// (the lines of its text too: a marked one is a place of g's)
			var own func(t *Thing)
			own = func(t *Thing) {
				byNode[t.Node] = t
				for _, l := range [][]*Thing{t.Body, t.Subs} {
					for _, c := range l {
						own(c)
					}
				}
			}
			own(t)
			t.Kids = build(n.Kids)
			if EmptySection(n) {
				t.None = MsgNone
			}
			if t.Kind == KindAsk {
				for _, o := range t.Kids {
					o.Chosen = t.Right.Reaction != "" && o.OptionKey == t.Right.Reaction
				}
			}
			out = append(out, t)
		}
		return out
	}
	for _, t := range build(r.Nodes) {
		if t.Kind == KindNotice {
			p.Notices = append(p.Notices, t)
		} else {
			p.Things = append(p.Things, t)
		}
	}
	for _, j := range b.Jumps(showHidden) {
		t := byNode[j.Node]
		if t == nil {
			continue
		}
		pl := Place{Key: t.Key, Title: report.PlainOf(j.Node.Text), To: firstStop(t), Line: j.Line, ClosedOnly: j.ClosedOnly}
		if j.Line {
			pl.To = t.Key
			for _, f := range j.Folds {
				pl.Open = append(pl.Open, f.Key)
			}
		}
		if len(p.Jumps) < MaxJumps {
			pl.Letter = JumpLetter(len(p.Jumps))
		}
		p.Jumps = append(p.Jumps, pl)
	}
	for _, l := range b.Lines(showHidden) {
		if l.Mark == MarkNone && !l.You {
			continue
		}
		nx := Next{Key: l.Node.Key}
		for _, f := range l.Folds {
			nx.Folds = append(nx.Folds, f.Key)
		}
		p.Next = append(p.Next, nx)
	}
	return p
}

// EmptySection says whether n is a Section that holds nothing: every
// screen shows MsgNone, faint, under its heading (rather than a bare
// heading, which reads as if something failed to show). A Section whose
// lines are all hidden is not shown at all, so it is not one of these.
func EmptySection(n *report.Node) bool {
	if n.Kind != report.KindSection {
		return false
	}
	for _, k := range n.Kids {
		if k.Kind != report.KindNotice {
			return false
		}
	}
	return true
}

var kinds = map[report.Kind]Kind{
	report.KindNotice: KindNotice, report.KindTitle: KindTitle, report.KindSection: KindSection,
	report.KindTodo: KindItem, report.KindDoing: KindItem, report.KindDone: KindItem,
	report.KindQuestion: KindAsk, report.KindChoice: KindOption, report.KindDoor: KindDoor,
	report.KindDetails: KindFold, report.KindPara: KindPara, report.KindPlain: KindList,
	report.KindCode: KindCode,
}

// thing is n as shown (not what it holds: Kids are the caller's).
func (b *Board) thing(n *report.Node, comments map[int]*Comment, showHidden bool) *Thing {
	t := &Thing{
		Kind: kinds[n.Kind], Node: n, Key: n.Key, Target: report.Target(n),
		Title: Spans(n.InlineText()), Note: n.Reason, Path: n.Path, URL: n.URL, Opens: OpensOf(n.URL), At: n.At,
		OptionKey: n.Label, Num: n.Num, Level: n.Level, Head: n.Head, Gap: n.Gap,
		Lang: n.Lang, Code: n.Code, Depth: n.Depth, Hidden: b.IsHidden(n),
	}
	if n.Kind == report.KindCode {
		t.CodeLines, t.CodeBase = CodeLines(n.Lang, n.Code), CodeBase(n.Lang)
	}
	if report.ContainsMarkTag(n.Reason) {
		t.NoteSpans = Spans(n.Reason)
	}
	if (n.Kind == report.KindPara && !n.Head) || n.Kind == report.KindPlain {
		if head, body, ok := HeadWord(n.Text); ok {
			t.HeadWord, t.Title = head, Spans(body)
		}
	}
	// The digits of its links, those of its row (LinkRow: a line of a
	// row's text, an Ask's option, names that row).
	row := LinkRow(n)
	if row != n && row.Key != "" {
		t.Row = row.Key
	}
	b.rowLinks(t.Title, row, b.LinkNums(n, showHidden)[n])
	switch n.Kind {
	case report.KindTodo:
		t.State = "todo"
	case report.KindDoing:
		t.State = "doing"
	case report.KindDone:
		t.State = "done"
	}
	body, gap := b.ShownBody(n, showHidden)
	for _, c := range body {
		ct := b.thing(c, comments, showHidden)
		ct.Gap = gap[c]
		t.Body = append(t.Body, ct)
	}
	for _, c := range n.Subs {
		t.Subs = append(t.Subs, b.thing(c, comments, showHidden))
	}
	if report.Line(n) {
		t.Line = true
		t.Seen = SeenOf(n)
		t.Token = t.Seen.Token()
		t.Actions = b.ActionsOf(n)
		t.Mark, t.Bar = b.MarkOf(n), b.LookBar(n)
		t.Right = b.RightOf(n)
		t.Links = b.LinksOf(n, showHidden)
		t.Codes = b.CodesOf(n, showHidden)
		t.Dest = b.DestOf(n, showHidden)
		return t
	}
	if !Stops(n) {
		return t
	}
	t.Stop = true
	t.Links = b.LinksOf(n, showHidden)
	t.Codes = b.CodesOf(n, showHidden)
	t.Dest = b.DestOf(n, showHidden)
	t.Seen = SeenOf(n)
	t.Token = t.Seen.Token()
	t.Open = StartsOpen(n)
	t.CanOpen = b.CanOpen(n, showHidden)
	t.Actions = b.ActionsOf(n)
	t.Mark, t.Bar = b.MarkOf(n), b.LookBar(n)
	t.You = n.Wait == "you" && !t.Hidden
	t.Right = b.RightOf(n)
	if !t.Right.At.IsZero() {
		t.Right.AtText = AtWord(t.Right.At, Clock())
	}
	t.Sign, t.OpenSign = SignOf(n, t.CanOpen, false, t.Hidden), SignOf(n, t.CanOpen, true, t.Hidden)
	if t.Target != "" {
		var done []*Comment
		for _, th := range b.State.On(t.Target) {
			switch c := comments[th.N]; {
			case c == nil:
			case c.Finished:
				done = append(done, c)
			default:
				t.Comments = append(t.Comments, c)
			}
		}
		t.Comments = append(t.Comments, done...)
		if len(done) > 0 {
			t.DoneFold = DoneFoldWord(len(done))
		}
	}
	return t
}

func (b *Board) comment(t *board.Thought) *Comment {
	c := &Comment{N: t.N, Text: strings.TrimSpace(t.Text), Target: t.ID, About: b.About(t),
		Word: b.ThoughtWord(t), Finished: t.Finished()}
	if t.ID != "" {
		if n := report.ByID(b.Report.Nodes, t.ID); n != nil && t.Title != "" && t.Title != n.Title() {
			c.TitleThen = t.Title
		}
	}
	if t.SettledState != "" {
		c.Settled, c.SettledHead = t.Settled, SettleHead(t.SettledState)
		c.Answers = b.Answers(t)
	} else {
		c.Note = b.ThoughtNote(t)
	}
	for _, m := range board.ReImageRef.FindAllStringSubmatch(t.Text, -1) {
		if n, err := strconv.Atoi(m[1]); err == nil {
			c.Images = append(c.Images, n)
		}
	}
	return c
}

// rowLinks makes the jumps among spans what they are: a link to a
// row in the report gets its Target; one to a row no longer there, or to
// row (the line's: LinkRow) itself, is plain text. Each link (a jump, or a link out that opens) gets its digit
// from nums, the digits of the line's links in order (LinkNums).
func (b *Board) rowLinks(spans []Span, row *report.Node, nums []int) {
	k := 0 // which link span of the line
	for i := range spans {
		s := &spans[i]
		if s.Style != StyleLink {
			continue
		}
		d := 0
		if k < len(nums) {
			d = nums[k]
		}
		k++
		if s.Target != "" {
			s.Num = d
			continue
		}
		id, ok := strings.CutPrefix(s.URL, "#")
		if !ok {
			if s.Opens != "" {
				s.Num = d
			}
			continue
		}
		if !b.Known(id) || (row != nil && row.ID == id) {
			// Gone, or the row itself (it is not counted): plain text.
			s.Style, s.URL = StylePlain, ""
			continue
		}
		s.URL, s.Target, s.Num = "", id, d
	}
}

// The report names a meaning; each screen maps its palette color locally.
var inlineColors = map[report.PieceKind]string{
	report.PieceKey: ColorYours, report.PieceOK: ColorMove, report.PieceWarn: ColorNeed,
	report.PieceBad: ColorBad, report.PieceQuiet: ColorQuiet,
}

// Spans is inline Markdown as runs of styled text: code spans (without
// backticks), links (their title, and the URL) and **bold**.
func Spans(s string) []Span {
	var out []Span
	add := func(text string, st Style, url string) {
		if text != "" {
			sp := Span{Text: text, Style: st, URL: url}
			if st == StyleLink {
				sp.Opens = OpensOf(url)
			}
			out = append(out, sp)
		}
	}
	for _, p := range report.Pieces(s) {
		switch p.Kind {
		case report.PieceKey, report.PieceOK, report.PieceWarn, report.PieceBad, report.PieceQuiet:
			style := StyleMark
			if p.Kind == report.PieceKey {
				style = StyleKey
			}
			out = append(out, Span{Text: p.Text, Style: style, Color: inlineColors[p.Kind]})
		case report.PieceInvalid:
			out = append(out, Span{Text: p.Text, Style: StylePlain, Literal: true})
		case report.PieceCode:
			add(p.Text, StyleCode, "")
		case report.PieceLink, report.PieceBare:
			add(p.Text, StyleLink, p.URL)
		case report.PieceBold:
			add(p.Text, StyleBold, "")
		default:
			add(p.Text, StylePlain, "")
		}
	}
	return out
}
