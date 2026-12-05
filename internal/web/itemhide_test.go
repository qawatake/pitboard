package web

import (
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/qawatake/pitboard/internal/board"
	"github.com/qawatake/pitboard/internal/page"
)

// The first-level "- " lines of an Item's contents hide in the browser as
// in the terminal (the viewer's itemhide_test.go): the ids in the names are
// the rows of the acceptance table.

const itemHideSrc = `<Title>ボード</Title>
<Section title="進行中">
  <Item id="impl" state="doing">最小版を実装する
    段落の行
    - 解析を書く
    - 描画を書く
      - 入れ子 A
        - 入れ子の入れ子
    1. 番号の行
    - [設計](https://example.com/a)
  </Item>
  <Item id="docs">文書を直す
    - 解析を書く
  </Item>
  - 解析を書く
</Section>
`

const (
	wParse = "impl/-1:解析を書く"
	wDraw  = "impl/-1:描画を書く"
	wNestA = "impl/-1:描画を書く/-1:入れ子 A"
	wNum   = "impl/n1:1. 番号の行"
	wLink  = "impl/-1:[設計](https://example.com/a)"
)

// wthing is a line as the browser gets it, with its contents.
type wthing struct {
	Kind, Key, Token, Sign string
	Stop, Line, Hidden     bool
	CanOpen, Gap           bool
	Kids, Body, Subs       []*wthing
	Links                  []page.Link
	Actions                page.Actions
}

type wpage struct {
	Hidden   int
	Say      string
	Things   []*wthing
	Comments []struct {
		N         int
		GoRefusal string
	}
	raw   json.RawMessage
	lines map[string]*wthing
}

// get is the page (with H: hidden lines shown), its lines by key.
func (f *fixture) get(hidden bool) *wpage {
	f.t.Helper()
	path := "/api/page"
	if hidden {
		path += "?hidden=1"
	}
	resp := f.req("GET", path, nil, nil)
	b, _ := io.ReadAll(resp.Body)
	p := &wpage{raw: b, lines: map[string]*wthing{}}
	if err := json.Unmarshal(b, p); err != nil {
		f.t.Fatal(err)
	}
	var walk func([]*wthing)
	walk = func(ts []*wthing) {
		for _, t := range ts {
			p.lines[t.Key] = t
			walk(t.Kids)
			walk(t.Body)
			walk(t.Subs)
		}
	}
	walk(p.Things)
	return p
}

// x presses x on line key of p (the person moved the cursor there a while
// ago).
func (f *fixture) x(p *wpage, key string, hidden bool) Result {
	f.t.Helper()
	t := p.lines[key]
	if t == nil {
		f.t.Fatalf("no line %q", key)
	}
	return f.act("tab1", Act{Action: "key", Key: "x", Target: key, Seen: t.Token, ShowHidden: hidden, Cur: Cur{How: "person", Ago: 5000}})
}

func (f *fixture) hint(p *wpage, key string, hidden bool) []string {
	f.t.Helper()
	t := p.lines[key]
	r := f.act("tab1", Act{Action: "hint", Target: key, Seen: t.Token, ShowHidden: hidden, Cur: Cur{How: "person", Ago: 5000}})
	var out []string
	for _, h := range r.Offer.Hints {
		out = append(out, h.Key+" "+h.Word)
	}
	return out
}

func TestWebItemLineHides(t *testing.T) { // A1 A2 B1 B3 E1 E2 D1 D2 D3 I3
	f := setupWith(t, itemHideSrc)
	p := f.get(false)
	if !p.lines[wParse].Actions.Hide || p.lines[wNestA].Actions.Hide || p.lines[wNum].Actions.Hide {
		t.Fatalf("actions: %+v %+v %+v", p.lines[wParse].Actions, p.lines[wNestA].Actions, p.lines[wNum].Actions)
	}
	if h := strings.Join(f.hint(p, wParse, false), ","); h != "c 行に書く,x 隠す" {
		t.Errorf("B1: %s", h)
	}
	if r := f.x(p, wParse, false); !r.OK || r.Message != "隠しました (H で表示、u で戻す)" {
		t.Fatalf("x: %+v", r)
	}
	evs := f.st.Events()
	if len(evs) != 1 || evs[0].Key != "Line|impl\n-|解析を書く" || evs[0].Title != "解析を書く" {
		t.Fatalf("events %+v", evs)
	}
	p = f.get(false)
	if p.lines[wParse] != nil || p.lines["docs/-1:解析を書く"] == nil || p.lines["-1:解析を書く"] == nil || p.Hidden != 1 {
		t.Errorf("after x: hidden %d %v", p.Hidden, p.lines[wParse])
	}
	if r := f.x(p, wDraw, false); !r.OK {
		t.Fatalf("x: %+v", r)
	}
	p = f.get(false)
	if p.lines[wDraw] != nil || p.lines[wNestA] != nil || p.Hidden != 2 {
		t.Errorf("A2 E2: hidden %d", p.Hidden)
	}
	// D1 I3: with H, shown faint (Hidden: the page draws ⌀).
	p = f.get(true)
	if d := p.lines[wDraw]; d == nil || !d.Hidden || p.lines[wNestA] == nil || p.lines[wNestA].Hidden {
		t.Fatalf("with H: %+v", d)
	}
	if h := strings.Join(f.hint(p, wDraw, true), ","); !strings.Contains(h, "x 表示に戻す") {
		t.Errorf("B3: %s", h)
	}
	if r := f.x(p, wNestA, true); r.OK || r.Message != page.MsgNoHide {
		t.Errorf("D3: %+v", r)
	}
	if r := f.x(p, wDraw, true); !r.OK || r.Message != "表示に戻しました (u で戻す)" {
		t.Errorf("D2: %+v", r)
	}
}

func TestWebItemTextLinesDoNotHide(t *testing.T) { // A3 A5 A6 B2
	f := setupWith(t, itemHideSrc)
	p := f.get(false)
	for _, k := range []string{wNestA, wNum, "impl/p1:段落の行"} {
		if h := strings.Join(f.hint(p, k, false), ","); strings.Contains(h, "x ") {
			t.Errorf("%s offers x: %s", k, h)
		}
		if r := f.x(p, k, false); r.OK || r.Message != page.MsgNoHide {
			t.Errorf("%s: %+v", k, r)
		}
	}
	if len(f.st.Events()) != 0 {
		t.Errorf("recorded: %+v", f.st.Events())
	}
}

// C1 C2 C3 C4: where the page's cursor goes when x takes its line away
// (state.js placed), and a second x pressed fast is dropped.
func TestWebItemLineCursor(t *testing.T) {
	f := setupWith(t, itemHideSrc)
	before := f.get(false)
	f.x(before, wDraw, false)
	after := f.get(false)
	out := keysScript(t, `
import { navKeys, placed } from './state.js';
const before = `+string(before.raw)+`;
const after = `+string(after.raw)+`;
const ui = { cur: '`+wDraw+`', going: '`+wDraw+`', panel: false, open: { impl: true }, lastIndex: 0 };
ui.lastIndex = navKeys(before, ui).indexOf(ui.cur);
const u = placed(ui, after, 1);
console.log(u.cur + '|' + u.how);
`)
	if out != wNum+"|app" {
		t.Errorf("C2: %s", out)
	}
	// C4: x again on the line moved to, at once: dropped.
	r := f.act("tab1", Act{Action: "key", Key: "x", Target: wNum, Seen: after.lines[wNum].Token, Cur: Cur{How: "app", Ago: 50}})
	if r.OK || len(f.st.Events()) != 1 {
		t.Errorf("C4: %+v", r)
	}
	// C3: the last line of the contents: the cursor goes past the Item.
	f2 := setupWith(t, "<Section title=\"s\">\n<Item id=\"a\">t\n  - 一\n  - 二\n</Item>\n<Item id=\"docs\">d</Item>\n</Section>")
	before = f2.get(false)
	f2.x(before, "a/-1:二", false)
	after = f2.get(false)
	out = keysScript(t, `
import { navKeys, placed } from './state.js';
const before = `+string(before.raw)+`;
const after = `+string(after.raw)+`;
const ui = { cur: 'a/-1:二', going: 'a/-1:二', panel: false, open: { a: true }, lastIndex: 0 };
ui.lastIndex = navKeys(before, ui).indexOf(ui.cur);
console.log(placed(ui, after, 1).cur + '|' + navKeys(after, ui).join(','));
`)
	if !strings.HasPrefix(out, "docs|") || strings.Contains(out, "二") {
		t.Errorf("C3: %s", out)
	}
}

func TestWebItemLineOpens(t *testing.T) { // H4 (Q8)
	f := setupWith(t, "<Section title=\"s\">\n<Item id=\"a\">t\n  - 一\n</Item>\n</Section>")
	p := f.get(false)
	if !p.lines["a"].CanOpen {
		t.Fatal("does not open")
	}
	f.x(p, "a/-1:一", false)
	p = f.get(false)
	if a := p.lines["a"]; a.CanOpen || len(a.Body) != 0 || a.Sign == page.SignClosed {
		t.Errorf("all hidden: %+v", a)
	}
	if h := strings.Join(f.hint(p, "a", false), ","); strings.Contains(h, "enter") {
		t.Errorf("offers %s", h)
	}
	if p = f.get(true); !p.lines["a"].CanOpen || len(p.lines["a"].Body) != 1 {
		t.Errorf("with H: %+v", p.lines["a"])
	}
}

func TestWebItemLineLinksAndComments(t *testing.T) { // K1 J1 J2 J3 J4
	f := setupWith(t, itemHideSrc)
	p := f.get(false)
	if n := len(p.lines["impl"].Links); n != 1 {
		t.Fatalf("links %d", n)
	}
	f.act("tab1", Act{Action: "comment", Target: wParse, Seen: p.lines[wParse].Token, Text: "要らない"})
	f.act("tab1", Act{Action: "comment", Target: wNestA, Seen: p.lines[wNestA].Token, Text: "入れ子"})
	f.x(p, wLink, false)
	f.x(p, wParse, false)
	f.x(p, wDraw, false)
	p = f.get(false)
	if n := len(p.lines["impl"].Links); n != 0 {
		t.Errorf("K1: links of hidden lines: %+v", p.lines["impl"].Links)
	}
	if len(p.Comments) != 2 {
		t.Fatalf("J1: comments %+v", p.Comments)
	}
	for _, c := range p.Comments {
		if c.GoRefusal != page.MsgLinkHidden {
			t.Errorf("J2 J4: %+v", c)
		}
	}
	p = f.get(true)
	for _, c := range p.Comments {
		if c.GoRefusal != "" {
			t.Errorf("J3: %+v", c)
		}
	}
	if n := len(p.lines["impl"].Links); n != 1 {
		t.Errorf("links with H: %d", n)
	}
}

func TestWebItemLineReappears(t *testing.T) { // F2 F1 M5
	f := setupWith(t, itemHideSrc)
	p := f.get(false)
	f.x(p, wDraw, false)
	f.x(p, wParse, false)
	f.get(false)
	src := strings.Replace(strings.Replace(itemHideSrc, "入れ子 A", "入れ子 B", 1), "- 解析を書く\n    - 描画", "- 解析を直す\n    - 描画", 1)
	os.WriteFile(f.st.ReportPath(), []byte(src), 0o644)
	p = f.get(false)
	if p.Say != page.MsgReappeared+"描画を書く" {
		t.Errorf("say %q", p.Say)
	}
	if p.lines[wDraw] == nil || p.lines["impl/-1:解析を直す"] == nil {
		t.Error("not shown again")
	}
	// M5: what the terminal records, the browser shows.
	f2 := setupWith(t, itemHideSrc)
	f2.st.Append(board.Event{Op: "hide", Key: "Line|impl\n-|解析を書く", Title: "解析を書く"})
	if p := f2.get(false); p.lines[wParse] != nil || p.Hidden != 1 {
		t.Error("M5: a record from elsewhere does not hide it")
	}
}

func TestWebItemLineGap(t *testing.T) { // I2: no blank line left where it was
	f := setupWith(t, "<Section title=\"s\">\n<Item id=\"a\">t\n  段落\n\n  - 一\n  - 二\n</Item>\n</Section>")
	p := f.get(false)
	f.x(p, "a/-1:一", false)
	p = f.get(false)
	if b := p.lines["a"].Body; len(b) != 2 || !b[1].Gap {
		t.Errorf("the blank line before the hidden line goes to the next one: %+v", b[1])
	}
}

// The hint (Offer) of the browser knows the page shows hidden lines
// (Touch.ShowHidden): an Item whose contents are all hidden opens only
// then.
func TestWebItemLineHintShowHidden(t *testing.T) { // H4 (Q8) B3
	f := setupWith(t, "<Section title=\"s\">\n<Item id=\"a\">t\n  - 一\n</Item>\n</Section>")
	p := f.get(false)
	f.x(p, "a/-1:一", false)
	if h := strings.Join(f.hint(f.get(false), "a", false), ","); strings.Contains(h, "enter") {
		t.Errorf("H off: %s", h)
	}
	if h := strings.Join(f.hint(f.get(true), "a", true), ","); !strings.Contains(h, "enter 開く") {
		t.Errorf("H on: %s", h)
	}
}

// G2 G3 M1: the key holds the Item's id; the same text elsewhere stays, and
// an old record of a Section's line hides no Item line.
func TestWebItemLineKeyHasTheItem(t *testing.T) {
	f := setupWith(t, itemHideSrc)
	p := f.get(false)
	f.x(p, wParse, false)
	p = f.get(false)
	if p.lines["docs/-1:解析を書く"] == nil || p.lines["-1:解析を書く"] == nil {
		t.Error("G2 G3: the same text in docs or the Section went")
	}
	if e := f.st.Events(); e[0].Key != "Line|impl\n-|解析を書く" {
		t.Errorf("key %q", e[0].Key)
	}
	f2 := setupWith(t, itemHideSrc)
	f2.st.Append(board.Event{Op: "hide", Key: "-|解析を書く", Title: "解析を書く"})
	p = f2.get(false)
	if p.lines["-1:解析を書く"] != nil || p.lines[wParse] == nil || p.lines["docs/-1:解析を書く"] == nil || p.Hidden != 1 {
		t.Errorf("M1: hidden %d", p.Hidden)
	}
}

// B4: the bar drops keys by measuring them in the browser (bar.js fit),
// which go test cannot; what it drops by is the hint's Do (DropRank), the
// same for a line of an Item's contents as for a Section's "- " line.
func TestWebItemLineHintsAsASectionLine(t *testing.T) {
	f := setupWith(t, itemHideSrc)
	p := f.get(false)
	do := func(key string) string {
		r := f.act("tab1", Act{Action: "hint", Target: key, Seen: p.lines[key].Token, Cur: Cur{How: "person", Ago: 5000}})
		var out []string
		for _, h := range r.Offer.Hints {
			out = append(out, h.Do+" "+h.Key)
		}
		return strings.Join(out, ",")
	}
	if a, b := do(wParse), do("-1:解析を書く"); a != b {
		t.Errorf("an Item's line %q, a Section's %q", a, b)
	}
}

// I3: the page draws a hidden line of an Item's contents (with H) faint,
// ⌀ for its own mark (parts/text.js, under node with a small DOM).
func TestWebItemLineDrawnHidden(t *testing.T) {
	f := setupWith(t, itemHideSrc)
	p := f.get(false)
	f.x(p, wDraw, false)
	p = f.get(true)
	out := partsScript(t, `
import { block } from './parts/text.js';
const page = `+string(p.raw)+`;
const impl = page.Things.flatMap((t) => t.Kids || []).find((t) => t.Key === 'impl');
const cx = { line: (t, box) => box };
for (const t of impl.Body) {
  if (t.Kind !== 'list') continue;
  const d = block(cx, t);
  const lm = d.children[0].children[0];
  console.log(d.className + '|' + lm.textContent + '|' + d.text());
}
`)
	if !strings.Contains(out, "li hidden|⌀|⌀描画を書く (隠した行)") || !strings.Contains(out, "li|·|·解析を書く") {
		t.Errorf("drawn:\n%s", out)
	}
}

// partsScript runs script under node with the page's modules (static/)
// beside it and a small stand-in for the DOM; skipped without node.
func partsScript(t *testing.T, script string) string {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not on PATH")
	}
	dir := t.TempDir()
	for _, f := range []string{"dom.js", "state.js", "parts/text.js", "parts/row.js", "parts/code.js"} {
		b, err := staticFS.ReadFile("static/" + f)
		if err != nil {
			t.Fatal(err)
		}
		os.MkdirAll(filepath.Dir(filepath.Join(dir, f)), 0o755)
		if err := os.WriteFile(filepath.Join(dir, f), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"type":"module"}`), 0o644)
	os.WriteFile(filepath.Join(dir, "test.js"), []byte(fakeDOM+script), 0o644)
	out, err := exec.Command(node, filepath.Join(dir, "test.js")).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	return strings.TrimSpace(string(out))
}

// fakeDOM is enough of document for the parts to build elements.
const fakeDOM = `
class N {
  constructor(tag) { this.tagName = tag; this.children = []; this.className = ''; this.dataset = {}; this.attrs = {}; this.own = ''; this.style = { setProperty() {} }; }
  get classList() { const n = this; return {
    add: (...c) => { n.className = [...new Set((n.className + ' ' + c.join(' ')).trim().split(/\s+/))].join(' '); },
    remove: (c) => { n.className = n.className.split(/\s+/).filter((x) => x !== c).join(' '); },
    contains: (c) => n.className.split(/\s+/).includes(c),
    toggle: (c, on) => { if (on === undefined) on = !n.classList.contains(c); if (on) n.classList.add(c); else n.classList.remove(c); },
  }; }
  set textContent(s) { this.own = String(s); this.children = []; }
  get textContent() { return this.own + this.children.map((c) => c.textContent).join(''); }
  appendChild(c) { if (c.frag) this.children.push(...c.children); else this.children.push(c); return c; }
  append(...cs) { for (const c of cs) this.appendChild(typeof c === 'string' ? document.createTextNode(c) : c); }
  prepend(c) { this.children.unshift(c); }
  setAttribute(k, v) { this.attrs[k] = v; }
  querySelector() { return null; }
  text() { return this.textContent.replace(/\s+/g, ' ').trim(); }
}
globalThis.document = {
  createElement: (t) => new N(t),
  createTextNode: (s) => { const n = new N('#text'); n.own = s; return n; },
  createDocumentFragment: () => { const n = new N('#frag'); n.frag = true; return n; },
};
`
