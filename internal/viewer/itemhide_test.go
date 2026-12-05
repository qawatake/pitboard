package viewer

import (
	"os"
	"strings"
	"testing"

	"github.com/qawatake/pitboard/internal/board"
	"github.com/qawatake/pitboard/internal/page"
	"github.com/qawatake/pitboard/internal/report"
)

// The first-level "- " lines of an Item's contents hide (with the lines
// nested under them), in the terminal as in the browser (the web's
// itemhide_test.go). The ids in the names are the rows of the
// acceptance table (A1 ...).

const itemHideReport = `<Title>ボード</Title>
<Section title="進行中">
  <Item id="impl" state="doing">最小版を実装する
    段落の行
    - 解析を書く
    - 描画を書く
      - 入れ子 A
        - 入れ子の入れ子
    1. 番号の行
    <Code>
    go test
    </Code>
  </Item>
  <Item id="docs">文書を直す
    - 解析を書く
  </Item>
  - 解析を書く
</Section>
`

// The keys of the lines of the report above.
const (
	kParse   = "impl/-1:解析を書く"
	kDraw    = "impl/-1:描画を書く"
	kNestA   = "impl/-1:描画を書く/-1:入れ子 A"
	kNestAA  = "impl/-1:描画を書く/-1:入れ子 A/-1:入れ子の入れ子"
	kNum     = "impl/n1:1. 番号の行"
	kPara    = "impl/p1:段落の行"
	kCode    = "impl/c1:go test"
	kDocs    = "docs/-1:解析を書く"
	kSection = "-1:解析を書く"
	keyParse = "Line|impl\n-|解析を書く"
	keyDraw  = "Line|impl\n-|描画を書く\n  -入れ子 A\n    -入れ子の入れ子"
)

// itemHide is a viewer on src with impl open (the other Items too).
func itemHide(t *testing.T, src string) (*app, *board.Store, *view) {
	t.Helper()
	st := testStore(t)
	os.WriteFile(st.ReportPath(), []byte(src), 0o644)
	a := testApp(t, st)
	pv := a.top()
	for _, id := range []string{"impl", "docs", "a", "b", "f"} {
		pv.open[id] = true
	}
	a.draw()
	return a, st, pv
}

// press puts the cursor on key (the person moved it there, long enough
// ago) and presses r.
func press(t *testing.T, a *app, pv *view, key string, r rune) {
	t.Helper()
	if index(pv.navKeys(), key) < 0 {
		t.Fatalf("%q is not a stop: %q", key, pv.navKeys())
	}
	pv.cur, pv.placed, pv.lock, pv.auto = key, false, false, ""
	a.draw()
	a.handle(key2(r))
	a.draw()
}

func key2(r rune) key { return key{r: r} }

func hides(st *board.Store) []board.Event {
	var out []board.Event
	for _, e := range st.Events() {
		if e.Op == "hide" || e.Op == "unhide" {
			out = append(out, e)
		}
	}
	return out
}

func TestItemLineHides(t *testing.T) { // A1 B1 C1 E1 D4
	a, st, pv := itemHide(t, itemHideReport)
	n := pv.nodeAt(kParse)
	if k := report.HideKey(n); k != keyParse {
		t.Fatalf("key %q", k)
	}
	// B1: the hint line offers x and c, as on a "- " line of a Section.
	var on, sec []string
	for _, h := range a.b.Offer(n, pv.touch()).Hints {
		on = append(on, h.Do+" "+h.Key+" "+h.Word)
	}
	for _, h := range a.b.Offer(pv.nodeAt(kSection), pv.touch()).Hints {
		sec = append(sec, h.Do+" "+h.Word)
	}
	if strings.Join(on, ",") != "comment c 行に書く,hide x 隠す" || len(sec) != 2 {
		t.Errorf("hints %q (a Section's line: %q)", on, sec)
	}
	press(t, a, pv, kParse, 'x')
	evs := hides(st)
	if len(evs) != 1 || evs[0].Op != "hide" || evs[0].Key != keyParse || evs[0].Title != "解析を書く" {
		t.Fatalf("events %+v", evs)
	}
	if a.msg != "隠しました (H で表示、u で戻す)" || a.b.Unsent != 1 {
		t.Errorf("msg %q unsent %d", a.msg, a.b.Unsent)
	}
	if index(pv.navKeys(), kParse) >= 0 {
		t.Error("the hidden line is still a stop")
	}
	// The same text in docs and in the Section stays (G2 G3).
	if index(pv.navKeys(), kDocs) < 0 || index(pv.navKeys(), kSection) < 0 {
		t.Errorf("the same text elsewhere went: %q", pv.navKeys())
	}
	if c := pv.hiddenCount(); c != 1 {
		t.Errorf("hidden count %d", c)
	}
	if s := bottomLine(t, a); !strings.Contains(s, "隠した行 1") {
		t.Errorf("hint line %q", s)
	}
	// C1: the cursor goes to the next line; x there is dropped once.
	if pv.cur != kDraw {
		t.Fatalf("cursor %q", pv.cur)
	}
	a.handle(key2('x'))
	if a.msg != page.MsgSettlingHide || len(hides(st)) != 1 {
		t.Errorf("x on the line moved to: %q %+v", a.msg, hides(st))
	}
	// D4: u brings it back.
	a.handle(key2('u'))
	a.draw()
	if a.msg != "隠したのを取り消しました: 解析を書く" || index(pv.navKeys(), kParse) < 0 || a.b.Unsent != 0 {
		t.Errorf("undo: %q unsent %d", a.msg, a.b.Unsent)
	}
}

// bottomLine is the last line of the screen.
func bottomLine(t *testing.T, a *app) string {
	t.Helper()
	ls, _ := screen(t, a)
	for i := len(ls) - 1; i >= 0; i-- {
		if strings.TrimSpace(ls[i]) != "" {
			return ls[i]
		}
	}
	return ""
}

func TestItemLineHidesWithNested(t *testing.T) { // A2 C2 E2 D1 D2 D3 D6 I3
	a, st, pv := itemHide(t, itemHideReport)
	press(t, a, pv, kDraw, 'x')
	evs := hides(st)
	if len(evs) != 1 || evs[0].Key != keyDraw {
		t.Fatalf("events %+v", evs)
	}
	for _, k := range []string{kDraw, kNestA, kNestAA} {
		if index(pv.navKeys(), k) >= 0 {
			t.Errorf("%q still a stop", k)
		}
	}
	if s := shown(a); strings.Contains(s, "入れ子") || strings.Contains(s, "描画を書く") {
		t.Errorf("drawn:\n%s", s)
	}
	if pv.cur != kNum { // C2: past the nested lines that went with it
		t.Errorf("cursor %q", pv.cur)
	}
	if c := pv.hiddenCount(); c != 1 { // E2: the nested lines are not counted
		t.Errorf("hidden count %d", c)
	}
	// D1, I3: H shows it faint, ⌀ for its mark (in the column of the list's
	// own mark, where ✎ goes); the nested lines under it as they were.
	a.handle(key2('H'))
	a.draw()
	s := shown(a)
	if !strings.Contains(s, "⌀ 描画を書く") || !strings.Contains(s, "入れ子 A") || strings.Contains(s, "⌀ 入れ子") {
		t.Errorf("with H:\n%s", s)
	}
	if b := a.hiddenCount().plain(); b != "隠した行 1 (表示中)" {
		t.Errorf("count while shown: %q", b)
	}
	col := func(sub string) int {
		for _, l := range strings.Split(s, "\n") {
			if i := strings.Index(l, sub); i >= 0 {
				return len([]rune(l[:i]))
			}
		}
		return -1
	}
	if col("⌀ 描画を書く") != col("· 解析を書く") {
		t.Errorf("⌀ is not in the list's mark column:\n%s", s)
	}
	// B3: x shows it again there.
	var hint []string
	for _, h := range a.b.Offer(pv.nodeAt(kDraw), page.Touch{ShowHidden: true}).Hints {
		hint = append(hint, h.Key+" "+h.Word)
	}
	if !strings.Contains(strings.Join(hint, ","), "x 表示に戻す") {
		t.Errorf("hints %q", hint)
	}
	// D3: a nested line under it does not show again on its own.
	press(t, a, pv, kNestA, 'x')
	if a.msg != page.MsgNoHide || len(hides(st)) != 1 {
		t.Errorf("x on a nested line: %q %+v", a.msg, hides(st))
	}
	// D2: x on it shows it again.
	press(t, a, pv, kDraw, 'x')
	evs = hides(st)
	if len(evs) != 2 || evs[1].Op != "unhide" || evs[1].Key != keyDraw || a.msg != "表示に戻しました (u で戻す)" {
		t.Fatalf("unhide: %q %+v", a.msg, evs)
	}
	// D6: u hides it again.
	a.handle(key2('u'))
	if a.msg != "表示に戻したのを取り消しました: 描画を書く" || !a.b.IsHidden(pv.nodeAt(kDraw)) {
		t.Errorf("undo unhide: %q", a.msg)
	}
}

func TestItemTextLinesDoNotHide(t *testing.T) { // A3 A4 A5 A6 A7 B2
	for _, k := range []string{kNestA, kNestAA, kNum, kPara, kCode} {
		a, st, pv := itemHide(t, itemHideReport)
		for _, h := range a.b.Offer(pv.nodeAt(k), pv.touch()).Hints {
			if h.Key == "x" {
				t.Errorf("%s offers x", k)
			}
		}
		press(t, a, pv, k, 'x')
		if a.msg != page.MsgNoHide || len(st.Events()) != 0 {
			t.Errorf("%s: %q %+v", k, a.msg, st.Events())
		}
	}
}

func TestItemLineLevels(t *testing.T) { // A8 A9
	src := "<Section title=\"s\">\n<Item id=\"a\">t\n  - 一\n      - 二\n</Item>\n<Item id=\"b\">u\n  段落\n\n  - 三\n</Item>\n</Section>"
	a, st, pv := itemHide(t, src)
	press(t, a, pv, "a/-1:一/-1:二", 'x')
	if a.msg != page.MsgNoHide {
		t.Errorf("a line indented 2 levels at once is nested: %q", a.msg)
	}
	press(t, a, pv, "b/-1:三", 'x')
	if evs := hides(st); len(evs) != 1 || evs[0].Key != "Line|b\n-|三" {
		t.Errorf("a list line after a paragraph and a blank line: %+v", evs)
	}
	press(t, a, pv, "a/-1:一", 'x')
	if evs := hides(st); len(evs) != 2 || evs[1].Key != "Line|a\n-|一\n  -二" {
		t.Errorf("一 with 二: %+v", evs)
	}
	if index(pv.navKeys(), "a/-1:一/-1:二") >= 0 {
		t.Error("二 went not with 一")
	}
}

func TestSectionLinesHideAsBefore(t *testing.T) { // A10 A11 G4 M1 M2
	src := itemHideReport + "<Fold title=\"f\">\n- 中\n  - 下\n</Fold>\n"
	a, st, pv := itemHide(t, src)
	press(t, a, pv, kSection, 'x')
	if evs := hides(st); len(evs) != 1 || evs[0].Key != "-|解析を書く" {
		t.Fatalf("a Section's line: %+v", evs)
	}
	// G4: the same text in the Items stays.
	if index(pv.navKeys(), kParse) < 0 || index(pv.navKeys(), kDocs) < 0 {
		t.Errorf("the Items' lines went with it: %q", pv.navKeys())
	}
	pv.open["fold:1"] = true
	a.draw()
	press(t, a, pv, "-1:中", 'x')
	if evs := hides(st); len(evs) != 2 || evs[1].Key != "-|中\n  -下" {
		t.Errorf("a Fold's line: %+v", evs)
	}
	// M1 M2: records written before (the same keys) hide what they hid.
	st2 := testStore(t)
	os.WriteFile(st2.ReportPath(), []byte(src), 0o644)
	st2.Append(board.Event{Op: "hide", Key: "-|解析を書く", Title: "解析を書く"})
	st2.Append(board.Event{Op: "hide", Key: "-|中\n  -下", Title: "中"})
	b := testApp(t, st2)
	if c := b.b.HiddenCount(); c != 2 {
		t.Errorf("count %d", c)
	}
	if b.b.IsHidden(report.ByID(b.rep.Nodes, "impl").Body[1]) || b.b.IsHidden(report.ByID(b.rep.Nodes, "docs").Body[0]) {
		t.Error("an old record of a Section's line hides the Items' lines")
	}
}

func TestItemLineCursor(t *testing.T) { // C3 C5
	src := "<Section title=\"s\">\n<Item id=\"a\">t\n  - 一\n  - 二\n</Item>\n<Item id=\"docs\">d</Item>\n</Section>"
	a, _, pv := itemHide(t, src)
	press(t, a, pv, "a/-1:二", 'x')
	if pv.cur != "docs" {
		t.Errorf("after the last line of the contents: %q", pv.cur)
	}
	// C5: j k do not stop at it.
	pv.cur = "a/-1:一"
	a.handle(key2('j'))
	if pv.cur != "docs" {
		t.Errorf("j from 一: %q", pv.cur)
	}
	a.handle(key2('k'))
	if pv.cur != "a/-1:一" {
		t.Errorf("k from docs: %q", pv.cur)
	}
}

func TestItemLineLateAndChanged(t *testing.T) { // C6 C7
	a, st, pv := itemHide(t, itemHideReport)
	seen := page.SeenOf(pv.nodeAt(kParse))
	if _, _, err := a.b.Hide(seen, false); err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.b.Hide(seen, false); err != page.ErrAlreadyHidden {
		t.Errorf("a late x: %v", err)
	}
	// C7: the AI rewrote the report before x.
	// The line's nested lines rewritten: what x hides is not what the
	// person saw.
	a, st, pv = itemHide(t, itemHideReport)
	pv.cur, pv.placed = kDraw, false
	a.draw()
	os.WriteFile(st.ReportPath(), []byte(strings.Replace(itemHideReport, "入れ子 A", "入れ子 B", 1)), 0o644)
	a.handle(key2('x'))
	if len(st.Events()) != 0 || a.msg != msgChanged {
		t.Errorf("x on a rewritten report: %q %+v", a.msg, st.Events())
	}
	// Its text rewritten: the line is gone, x records nothing.
	a, st, pv = itemHide(t, itemHideReport)
	pv.cur, pv.placed = kParse, false
	a.draw()
	os.WriteFile(st.ReportPath(), []byte(strings.Replace(itemHideReport, "- 解析を書く\n    - 描画", "- 解析を直す\n    - 描画", 1)), 0o644)
	a.handle(key2('x'))
	if len(st.Events()) != 0 {
		t.Errorf("x on a line rewritten: %+v", st.Events())
	}
}

func TestItemLineUndoAfterSend(t *testing.T) { // D5 D7 L1 L4
	a, st, pv := itemHide(t, itemHideReport)
	press(t, a, pv, kParse, 'x')
	if got := changes(t, st); got != "hide (1): 解析を書く in impl" {
		t.Errorf("changes %q", got)
	}
	a.loadEvents()
	// D7: the AI rewrote the line; u still takes the hide back.
	os.WriteFile(st.ReportPath(), []byte(strings.Replace(itemHideReport, "- 解析を書く\n    - 描画", "- 解析を直す\n    - 描画", 1)), 0o644)
	a.reload(pv)
	a.handle(key2('u'))
	if evs := st.Events(); evs[len(evs)-1].Op != "undo" {
		t.Fatalf("u: %+v", evs)
	}
	if index(pv.navKeys(), "impl/-1:解析を直す") < 0 {
		t.Error("the rewritten line is not shown")
	}
	sendAll(st)
	lines, _ := st.Changes()
	if len(lines) != 1 || lines[0] != "retract hide: 解析を書く in impl" {
		t.Errorf("changes %q", lines)
	}
	if h := board.ChangesHelp(lines); h != "(what these lines mean: pitboard help changes)" {
		t.Errorf("help line %q", h)
	}
}

func TestItemLineUndoingWord(t *testing.T) { // D5: 取り消し 未送信 on the line
	a, st, pv := itemHide(t, itemHideReport)
	press(t, a, pv, kParse, 'x')
	sendAll(st)
	a.loadEvents()
	a.handle(key2('u'))
	a.draw()
	if r := a.b.RightOf(pv.nodeAt(kParse)); r.Input.Text != page.UndoingWord {
		t.Errorf("right end %+v", r)
	}
	if s := shown(a); !strings.Contains(s, page.UndoingWord) {
		t.Errorf("not drawn:\n%s", s)
	}
}

func TestItemLineCounts(t *testing.T) { // E3 E4 E5 G1 H2 Q10 Q11
	src := strings.Replace(itemHideReport, "    段落の行\n", "    段落の行\n    - 同じ\n    - 同じ\n", 1)
	a, st, pv := itemHide(t, src)
	press(t, a, pv, "impl/-1:同じ", 'x')
	if evs := hides(st); len(evs) != 1 {
		t.Fatalf("%+v", evs)
	}
	for _, k := range []string{"impl/-1:同じ", "impl/-2:同じ"} {
		if index(pv.navKeys(), k) >= 0 {
			t.Errorf("G1: %s still shown", k)
		}
	}
	if c := pv.hiddenCount(); c != 2 {
		t.Errorf("E5: the lines gone from the screen are counted: %d", c)
	}
	pv.open["impl"] = false // E3
	if c := pv.hiddenCount(); c != 2 {
		t.Errorf("closed: %d", c)
	}
	pv.open["impl"] = true // H2
	a.draw()
	if index(pv.navKeys(), "impl/-1:同じ") >= 0 {
		t.Error("shown again after closing and opening")
	}
	press(t, a, pv, "impl", 'x') // E4
	if c := pv.hiddenCount(); c != 3 {
		t.Errorf("the Item and its lines: %d", c)
	}
}

func TestItemLineRewritten(t *testing.T) { // F1 F2 F3 F4 F5 F6 F7 F8 F9 F10
	rewrite := func(t *testing.T, line string, edit func(string) string) (*app, *view) {
		t.Helper()
		a, st, pv := itemHide(t, itemHideReport)
		press(t, a, pv, line, 'x')
		os.WriteFile(st.ReportPath(), []byte(edit(itemHideReport)), 0o644)
		a.msg = ""
		a.reload(pv)
		a.draw()
		return a, pv
	}
	r := strings.Replace
	cases := []struct {
		name, line string
		edit       func(string) string
		hidden     string // a key that is still hidden ("" none)
		shown      string // a key shown again
		msg        string
	}{
		{"F1 text", kParse, func(s string) string {
			return r(s, "- 解析を書く\n    - 描画", "- 解析を直す\n    - 描画", 1)
		}, "", "impl/-1:解析を直す", ""},
		{"F2 nested text", kDraw, func(s string) string { return r(s, "入れ子 A", "入れ子 B", 1) }, "", kDraw, page.MsgReappeared + "描画を書く"},
		{"F3 nested added", kDraw, func(s string) string { return r(s, "    1. 番号", "      - 足した\n    1. 番号", 1) }, "", kDraw, page.MsgReappeared + "描画を書く"},
		{"F4 the Item", kParse, func(s string) string {
			return r(s, `state="doing">最小版を実装する`, `state="done" status="済">最小版を作った`, 1)
		}, kParse, "", ""},
		{"F5 moved within", kParse, func(s string) string {
			s = r(s, "    - 解析を書く\n", "", 1)
			return r(s, "    段落の行\n", "    前の段落\n\n    段落の行\n    - 描画を書かない\n    - 解析を書く\n", 1)
		}, kParse, "", ""},
		{"F6 to docs", kParse, func(s string) string {
			s = r(s, "    - 解析を書く\n    - 描画", "    - 描画", 1)
			return r(s, "    - 解析を書く\n  </Item>\n  - 解析", "    - 解析を書く\n    - 解析を書く\n  </Item>\n  - 解析", 1)
		}, "", "docs/-2:解析を書く", ""},
		{"F7 nested now", kParse, func(s string) string {
			return r(s, "    段落の行\n    - 解析を書く", "    段落の行\n    - 上\n      - 解析を書く", 1)
		}, "", "impl/-1:上/-1:解析を書く", ""},
		{"F8 id", kParse, func(s string) string { return r(s, `id="impl"`, `id="impl2"`, 1) }, "", "impl2/-1:解析を書く", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a, pv := rewrite(t, c.line, c.edit)
			pv.open["impl2"] = true
			keys := pv.navKeys()
			if c.hidden != "" && index(keys, c.hidden) >= 0 {
				t.Errorf("%s shown again", c.hidden)
			}
			if c.shown != "" && index(keys, c.shown) < 0 {
				t.Errorf("%s not shown: %q", c.shown, keys)
			}
			if a.msg != c.msg {
				t.Errorf("msg %q, want %q", a.msg, c.msg)
			}
		})
	}
	// F9: the Item goes, and the hidden line with it. F10: written back,
	// it hides again.
	a, st, pv := itemHide(t, itemHideReport)
	press(t, a, pv, kParse, 'x')
	gone := strings.Replace(itemHideReport, "- 解析を書く\n    - 描画", "- 描画", 1)
	os.WriteFile(st.ReportPath(), []byte(gone), 0o644)
	a.reload(pv)
	if c := pv.hiddenCount(); c != 0 {
		t.Errorf("F9 count %d", c)
	}
	os.WriteFile(st.ReportPath(), []byte(itemHideReport), 0o644)
	a.reload(pv)
	if c := pv.hiddenCount(); c != 1 || index(pv.navKeys(), kParse) >= 0 {
		t.Errorf("F10: %d %q", c, pv.navKeys())
	}
}

func TestItemLineSameTextNested(t *testing.T) { // G5
	src := "<Section title=\"s\">\n<Item id=\"a\">t\n  - 同じ\n  - 同じ\n    - 下\n</Item>\n</Section>"
	a, _, pv := itemHide(t, src)
	press(t, a, pv, "a/-1:同じ", 'x')
	if index(pv.navKeys(), "a/-2:同じ") < 0 {
		t.Errorf("the one with nesting went too: %q", pv.navKeys())
	}
}

func TestItemLineOpenClose(t *testing.T) { // H1 H3 H4 (Q8)
	a, st, pv := itemHide(t, itemHideReport)
	pv.open["impl"] = false
	a.draw()
	if index(pv.navKeys(), kParse) >= 0 {
		t.Error("H1: a line of a closed Item is a stop")
	}
	// H3: a done Item's contents hide too.
	done := strings.Replace(itemHideReport, `state="doing"`, `state="done"`, 1)
	a, st, pv = itemHide(t, done)
	press(t, a, pv, kParse, 'x')
	if len(hides(st)) != 1 {
		t.Error("H3: not hidden in a done Item")
	}
	// H4: every line hidden, no note: drawn as an Item with nothing to
	// open (unless H shows them).
	src := "<Section title=\"s\">\n<Item id=\"a\">t\n  - 一\n  - 二\n</Item>\n</Section>"
	a, _, pv = itemHide(t, src)
	press(t, a, pv, "a/-1:一", 'x')
	press(t, a, pv, "a/-1:二", 'x')
	n := report.ByID(a.rep.Nodes, "a")
	if a.canOpen(pv, n) {
		t.Error("opens with nothing shown")
	}
	pv.cur = "a"
	a.draw()
	if s := shown(a); strings.Contains(s, "▾") || strings.Contains(s, "▸") || strings.Contains(s, "enter 開く") || strings.Contains(s, "enter 閉じる") {
		t.Errorf("drawn as openable:\n%s", s)
	}
	a.handle(key2('H'))
	a.draw()
	if !a.canOpen(pv, n) || !strings.Contains(shown(a), "⌀ 一") {
		t.Errorf("with H:\n%s", shown(a))
	}
}

func TestItemLineInFold(t *testing.T) { // H5 H6
	src := "<Section title=\"s\">\n<Fold id=\"f\" title=\"ふるい\">\n<Item id=\"a\">t\n  - 一\n  - 二\n</Item>\n</Fold>\n</Section>"
	a, st, pv := itemHide(t, src)
	press(t, a, pv, "a/-1:一", 'x')
	pv.open["f"] = false
	a.draw()
	if c := pv.hiddenCount(); c != 1 || !strings.Contains(shown(a), "ふるい") {
		t.Errorf("H5: %d\n%s", c, shown(a))
	}
	// H6: the Fold hidden, shown with H: a line in it hides; the Fold shown
	// again, the line stays hidden.
	pv.open["f"] = true
	press(t, a, pv, "f", 'x')
	a.handle(key2('H'))
	a.draw()
	press(t, a, pv, "a/-1:二", 'x')
	if evs := hides(st); len(evs) != 3 || evs[2].Key != "Line|a\n-|二" {
		t.Fatalf("H6: %+v", evs)
	}
	press(t, a, pv, "f", 'x') // unhide the Fold
	a.handle(key2('H'))
	a.draw()
	if index(pv.navKeys(), "a/-1:二") >= 0 || index(pv.navKeys(), "a") < 0 {
		t.Errorf("H6: %q", pv.navKeys())
	}
}

func TestItemLineInLook(t *testing.T) { // H7 H8 H10 H11 K4 (Q5)
	src := "<Section title=\"s\">\n<Item id=\"a\" look=\"y\" wait=\"you\">t\n  - 一\n  <Look>\n  - 見て\n  </Look>\n</Item>\n</Section>"
	a, st, pv := itemHide(t, src)
	look := report.ByID(a.rep.Nodes, "a").Body[1]
	if look.Wrap == nil {
		t.Fatal("no Look")
	}
	var marked []string
	for _, l := range a.b.Lines(false) {
		marked = append(marked, l.Node.Key)
	}
	if strings.Join(marked, ",") != "a,a/-1:見て" {
		t.Fatalf("marked %q", marked)
	}
	press(t, a, pv, "a/-1:見て", 'x')
	if len(hides(st)) != 1 {
		t.Fatal("H7: a line in a Look does not hide")
	}
	// H8 K4: its green mark is not shown nor counted; space passes it.
	for _, l := range a.b.Lines(false) {
		if l.Node == look {
			t.Error("space stops at the hidden line")
		}
	}
	if a.b.MarkOf(look) != page.MarkNone || len(a.b.UnreadIn(report.ByID(a.rep.Nodes, "a"))) != 1 {
		t.Errorf("mark %v, unread in a %d", a.b.MarkOf(look), len(a.b.UnreadIn(report.ByID(a.rep.Nodes, "a"))))
	}
	// H10 H11: the Item keeps its own ● and still waits on the person.
	n := report.ByID(a.rep.Nodes, "a")
	if !a.b.IsNew(n) {
		t.Errorf("the Item's mark went: new %v", a.b.IsNew(n))
	}
	you := false
	for _, l := range a.b.Lines(false) {
		you = you || (l.Node == n && l.You)
	}
	if !you {
		t.Error("H11: the Item no longer waits on the person")
	}
}

func TestNoticeLineHides(t *testing.T) { // H9 (Q3)
	src := "<Notice id=\"n\">お知らせ\n  - 一\n  - 二\n</Notice>\n<Title>t</Title>\n"
	a, st, pv := itemHide(t, src)
	n := report.ByID(a.rep.Nodes, "n").Body[0]
	if k := report.HideKey(n); k != "Line|n\n-|一" {
		t.Fatalf("key %q", k)
	}
	st.Append(board.Event{Op: "hide", Key: report.HideKey(n), Title: "一"})
	a.loadEvents()
	pv.open["n"] = true
	ls, _ := screen(t, a)
	if s := strings.Join(ls, "\n"); strings.Contains(s, "一") || !strings.Contains(s, "二") {
		t.Errorf("notice:\n%s", s)
	}
}

func TestItemLineWraps(t *testing.T) { // I1 I2
	long := strings.Repeat("長い行です。", 20)
	src := "<Section title=\"s\">\n<Item id=\"a\">t\n  - 一\n  - " + long + "\n  - 三\n</Item>\n<Item id=\"z\">z</Item>\n</Section>"
	a, _, pv := itemHide(t, src)
	if s := shown(a); !strings.Contains(s, "一\n\n") {
		t.Fatalf("the list is not loose:\n%s", s)
	}
	press(t, a, pv, "a/-1:"+long, 'x')
	s := shown(a)
	if strings.Contains(s, "長い行") {
		t.Errorf("I1: rows of it left:\n%s", s)
	}
	if !strings.Contains(s, "· 一\n") || strings.Contains(s, "一\n\n") {
		t.Errorf("I2: the lines left are tight:\n%s", s)
	}
}

func TestItemLineComments(t *testing.T) { // J1 J2 J3 J4 J5 J6 (Q9)
	a, st, pv := itemHide(t, itemHideReport)
	press(t, a, pv, kParse, 'c')
	if a.in == nil || a.in.id != "Line|impl\n解析を書く" {
		t.Fatalf("c: %+v", a.in)
	}
	a.handle(key{name: "esc"})
	if _, err := a.b.Comment("Line|impl\n解析を書く", "解析を書く", "これは要らない"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.b.Comment("Line|impl\n入れ子 A", "入れ子 A", "入れ子に"); err != nil {
		t.Fatal(err)
	}
	press(t, a, pv, kParse, 'x')
	press(t, a, pv, kDraw, 'x')
	th := a.b.State.Thoughts
	if len(a.b.Pending()) != 2 || th[0].ID != "Line|impl\n解析を書く" {
		t.Fatalf("J1: %+v", th)
	}
	for _, x := range th {
		if r := a.b.CommentGoRefusal(x, false); r != page.MsgLinkHidden {
			t.Errorf("J2 J4: %q: %q", x.ID, r)
		}
		if r := a.b.CommentGoRefusal(x, true); r != "" {
			t.Errorf("J3: %q: %q", x.ID, r)
		}
	}
	// J3: with H, o goes there and opens impl.
	a.handle(key2('H'))
	pv.open["impl"] = false
	a.view = viewComments
	a.lcur = th[0].N
	a.draw()
	a.handle(key2('o'))
	if a.view != viewReport || pv.cur != kParse || !pv.open["impl"] {
		t.Errorf("o: view %v cur %q open %v msg %q", a.view, pv.cur, pv.open["impl"], a.msg)
	}
	// J6: c on it while shown.
	press(t, a, pv, kParse, 'c')
	if a.in == nil {
		t.Error("J6: c does not write on a hidden line shown")
	}
	a.handle(key{name: "esc"})
	// J5: the AI rewrites it: shown again, the comment on a gone line.
	os.WriteFile(st.ReportPath(), []byte(strings.Replace(itemHideReport, "- 解析を書く\n    - 描画", "- 解析を直す\n    - 描画", 1)), 0o644)
	a.reload(pv)
	if !strings.Contains(changes(t, st), `thought 1 on line "解析を書く" in impl (now gone)`) {
		t.Errorf("J5: %s", changes(t, st))
	}
}

func TestItemLineLinks(t *testing.T) { // K1 K2 K3 (Q7)
	src := "<Section title=\"s\">\n<Item id=\"a\">t\n  - [設計](https://example.com/a)\n  - [もう一つ](https://example.com/b)\n  - [戻る](#z)\n</Item>\n<Item id=\"z\">z</Item>\n</Section>"
	a, _, pv := itemHide(t, src)
	press(t, a, pv, "a/-1:[設計](https://example.com/a)", 'x')
	n := report.ByID(a.rep.Nodes, "a")
	ls := a.b.LinksOf(n, false)
	if len(ls) != 2 || ls[0].URL != "https://example.com/b" || ls[0].Num != 1 {
		t.Errorf("K1: %+v", ls)
	}
	if ls := a.b.LinksOf(n, true); len(ls) != 3 || ls[0].URL != "https://example.com/a" {
		t.Errorf("with H: %+v", ls)
	}
	// K3: a jump to the Item goes to it.
	if f, ok := a.b.Follow("a"); !ok || f.Key != "a" || f.Hidden {
		t.Errorf("K3: %+v", f)
	}
	// K1 in the terminal: g lists only the links shown.
	pv.cur = "a"
	a.draw()
	a.handle(key2('g'))
	a.draw()
	if s := shown(a); strings.Contains(s, "設計") {
		t.Errorf("g:\n%s", s)
	}
}

func TestReadOnlyBoardDoesNotHide(t *testing.T) { // A12
	a, st, pv := itemHide(t, itemHideReport)
	a.b.NoSession = true
	for _, h := range a.b.Offer(pv.nodeAt(kParse), pv.touch()).Hints {
		if h.Key == "x" {
			t.Error("x offered")
		}
	}
	pv.cur = kParse
	a.handle(key2('x'))
	if len(st.Events()) != 0 {
		t.Error("recorded")
	}
}

func TestUnknownHideKeys(t *testing.T) { // M4: a key no line has is skipped
	st := testStore(t)
	os.WriteFile(st.ReportPath(), []byte(itemHideReport), 0o644)
	st.Append(board.Event{Op: "hide", Key: "Line|gone\n-|x", Title: "x"})
	st.Append(board.Event{Op: "hide", Key: "SomethingNew|1", Title: "y"})
	a := testApp(t, st)
	if c := a.b.HiddenCount(); c != 0 {
		t.Errorf("count %d", c)
	}
	if s := shown(a); !strings.Contains(s, "最小版を実装する") {
		t.Errorf("\n%s", s)
	}
}

// B4: narrow, the keys drop as on a "- " line of a Section (m goes
// before x there too).
func TestItemLineNarrowHint(t *testing.T) {
	a, _, pv := itemHide(t, itemHideReport)
	a.t.w = 40
	line := func(k string) string {
		pv.cur = k
		a.draw()
		return bottomLine(t, a)
	}
	if s, sec := line(kParse), line(kSection); s != sec || !strings.Contains(s, "x 隠す") || !strings.Contains(s, "? キー") {
		t.Errorf("40 columns: %q, a Section's line: %q", s, sec)
	}
}
