// Package guardtable is the table of what a key does on the cursor's line
// (page's guard), for the tests of every screen: page asks the guard, the
// terminal presses the keys, the browser posts them. One table, so the
// screens cannot drift apart.
package guardtable

import (
	"github.com/qawatake/pitboard/internal/board"
	"github.com/qawatake/pitboard/internal/page"
	"github.com/qawatake/pitboard/internal/report"
)

// Report is the report the cases run on.
const Report = `<Notice id="restart">開き直してください</Notice>
<Title>題</Title>

<Section title="s">
  <Item id="a">項目 a</Item>
  <Item id="b" state="doing" look="y">項目 b</Item>
  <Ask id="q">どちら
    <Option key="a">こちら</Option>
    <Option key="b">あちら</Option>
  </Ask>
  - ただの行
</Section>
`

// How the cursor came to its line.
const (
	Person   = "person"   // the person moved it there
	Placed   = "placed"   // the screen put it there at start
	Locked   = "locked"   // the line was rewritten under it
	Settling = "settling" // the screen just moved it there (after x, space, g)
	Settled  = "settled"  // the same, SettleDelay ago
)

// Case is one key on one line.
type Case struct {
	Name string
	Line string // the cursor's line (key)
	How  string
	Open bool   // the line is open (an Ask's options shown)
	Key  string // pressed once, or twice (Twice: the second is what counts); esc is "esc"
	// Answered is the answer the line has before the press ("" none):
	// given by an earlier screen, so not in this one's history (Answer).
	Answered string
	// Twice: the same key is pressed twice on the line.
	Twice bool
	Do    page.Do
	Msg   string // what the guard says when it does nothing
	// Op is what is recorded when it is done (react, hide, undo; "" nothing).
	Op string
}

// Answer is the record of c.Answered, to put in the store before the
// screen opens (false: none).
func Answer(c Case) (board.Event, bool) {
	if c.Answered == "" {
		return board.Event{}, false
	}
	nodes, _, _ := report.Parse(Report)
	n := report.ByID(nodes, c.Line)
	return board.Event{Op: "react", ID: c.Line, Value: c.Answered, Option: report.PlainOf(n.Choice(c.Answered).Text),
		Line: n.Sig(), Title: n.Title()}, true
}

// Cases is the table.
var Cases = []Case{
	{Name: "placed notice x hides", Line: "restart", How: Placed, Key: "x", Do: page.DoHide, Op: "hide"},
	{Name: "placed notice y does nothing", Line: "restart", How: Placed, Key: "y"},
	{Name: "placed item r reads", Line: "b", How: Placed, Key: "r", Do: page.DoRead},
	{Name: "placed item c writes", Line: "a", How: Placed, Key: "c", Do: page.DoComment},
	{Name: "placed item n does nothing", Line: "a", How: Placed, Key: "n"},
	{Name: "placed open ask waits", Line: "q", How: Placed, Open: true, Key: "a", Msg: page.MsgPlacedAnswer},
	{Name: "placed closed ask opens", Line: "q", How: Placed, Key: "b", Do: page.DoOpen},
	{Name: "locked x", Line: "a", How: Locked, Key: "x", Msg: page.MsgMoved},
	{Name: "locked r", Line: "a", How: Locked, Key: "r", Msg: page.MsgMoved},
	{Name: "locked c", Line: "a", How: Locked, Key: "c", Msg: page.MsgMoved},
	{Name: "locked option", Line: "q", How: Locked, Key: "a", Msg: page.MsgMoved},
	{Name: "settling x", Line: "a", How: Settling, Key: "x", Msg: page.MsgSettlingHide},
	{Name: "settling option", Line: "q", How: Settling, Open: true, Key: "b", Msg: page.MsgSettlingReact},
	{Name: "settling option twice", Line: "q", How: Settling, Open: true, Key: "b", Twice: true, Do: page.DoReact, Op: "react"},
	{Name: "settling x twice", Line: "a", How: Settling, Key: "x", Twice: true, Do: page.DoHide, Op: "hide"},
	{Name: "settling r reads", Line: "b", How: Settling, Key: "r", Do: page.DoRead},
	{Name: "settling c writes", Line: "a", How: Settling, Key: "c", Do: page.DoComment},
	{Name: "settled option", Line: "q", How: Settled, Open: true, Key: "a", Do: page.DoReact, Op: "react"},
	{Name: "person y on an item does nothing", Line: "a", How: Person, Key: "y"},
	{Name: "person n on an item does nothing", Line: "a", How: Person, Key: "n"},
	{Name: "person x", Line: "a", How: Person, Key: "x", Do: page.DoHide, Op: "hide"},
	{Name: "person option", Line: "q", How: Person, Open: true, Key: "b", Do: page.DoReact, Op: "react"},
	{Name: "person list x", Line: "-1:ただの行", How: Person, Key: "x", Do: page.DoHide, Op: "hide"},
	{Name: "person list y means nothing", Line: "-1:ただの行", How: Person, Key: "y"},
	{Name: "person stray key", Line: "a", How: Person, Key: "z"},
	{Name: "person r on a read line", Line: "a", How: Person, Key: "r"},
	// Clearing an answer: esc, or the answer's own key again.
	{Name: "person answer key again clears", Line: "q", How: Person, Open: true, Key: "a", Answered: "a", Do: page.DoClear, Op: "undo"},
	{Name: "person other option changes the answer", Line: "q", How: Person, Open: true, Key: "b", Answered: "a", Do: page.DoReact, Op: "react"},
	{Name: "person answer key on a closed ask opens", Line: "q", How: Person, Key: "a", Answered: "a", Do: page.DoOpen},
	{Name: "person esc clears a closed ask", Line: "q", How: Person, Key: "esc", Answered: "a", Do: page.DoClear, Op: "undo"},
	{Name: "person esc clears an open ask", Line: "q", How: Person, Open: true, Key: "esc", Answered: "b", Do: page.DoClear, Op: "undo"},
	{Name: "person esc on an unanswered ask does nothing", Line: "q", How: Person, Open: true, Key: "esc"},
	{Name: "person esc on an item does nothing", Line: "a", How: Person, Key: "esc"},
	{Name: "placed esc waits", Line: "q", How: Placed, Key: "esc", Answered: "a", Msg: page.MsgPlacedClear},
	{Name: "placed answer key again waits", Line: "q", How: Placed, Open: true, Key: "a", Answered: "a", Msg: page.MsgPlacedClear},
	{Name: "locked esc", Line: "q", How: Locked, Key: "esc", Answered: "a", Msg: page.MsgMoved},
	{Name: "settling esc", Line: "q", How: Settling, Key: "esc", Answered: "a", Msg: page.MsgSettlingClear},
	{Name: "settling answer key again", Line: "q", How: Settling, Open: true, Key: "a", Answered: "a", Msg: page.MsgSettlingClear},
	{Name: "settling esc twice", Line: "q", How: Settling, Key: "esc", Answered: "a", Twice: true, Do: page.DoClear, Op: "undo"},
	{Name: "settled esc", Line: "q", How: Settled, Key: "esc", Answered: "a", Do: page.DoClear, Op: "undo"},
}
