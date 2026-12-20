package web

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/qawatake/pitboard/internal/page"
)

// keysScript runs script (an ES module) with static/keys.js and state.js
// beside it, under node; the test is skipped without node.
func keysScript(t *testing.T, script string) string {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not on PATH")
	}
	dir := t.TempDir()
	for _, f := range []string{"keys.js", "state.js"} {
		b, err := staticFS.ReadFile("static/" + f)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, f), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"type":"module"}`), 0o644)
	os.WriteFile(filepath.Join(dir, "test.js"), []byte(script), 0o644)
	out, err := exec.Command(node, filepath.Join(dir, "test.js")).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	return strings.TrimSpace(string(out))
}

// l goes to the comments page and back to the report (the terminal's l
// goes to its comments screen and back); while the page is not connected
// it does not leave the report.
func TestLSwitchesPages(t *testing.T) {
	out := keysScript(t, `
import { intentOf } from './keys.js';
const page = { Things: [], Comments: [] };
const ui = (o) => ({ mode: 'normal', panel: false, cur: '', conn: 'live', ...o });
const ev = { key: 'l', target: {} };
const of = (u) => JSON.stringify(intentOf(ev, u, page));
console.log([
  of(ui({})),
  of(ui({ panel: true, mode: 'comments', cur: '#l:1' })),
  of(ui({ conn: 'gone' })),
  JSON.stringify(intentOf({ key: 'l', target: { tagName: 'TEXTAREA' } }, ui({ mode: 'editor' }), page)),
].join('\n'));
`)
	want := strings.Join([]string{`{"do":"openPanel"}`, `{"do":"closePanel"}`, `{"do":"none"}`, `null`}, "\n")
	if out != want {
		t.Errorf("intents:\n%s\nwant:\n%s", out, want)
	}
}

// esc on the cursor's line goes to the server's guard (it clears an
// answered Ask's answer; elsewhere it does nothing); on the comments page
// it goes back to the report, and with no line under the cursor it is not
// the page's.
func TestEscPressesOnALine(t *testing.T) {
	out := keysScript(t, `
import { intentOf } from './keys.js';
const page = { Things: [{ Key: 'q', Kind: 'ask', Stop: true }], Comments: [] };
const ui = (o) => ({ mode: 'normal', panel: false, cur: 'q', conn: 'live', ...o });
const of = (u, target = {}) => JSON.stringify(intentOf({ key: 'Escape', target }, u, page));
console.log([
  of(ui({})),
  of(ui({ panel: true, mode: 'comments' })),
  of(ui({ cur: '' })),
  of(ui({}), { tagName: 'TEXTAREA' }),
].join('\n'));
`)
	want := strings.Join([]string{`{"do":"press","key":"esc"}`, `{"do":"closePanel"}`, `null`, `null`}, "\n")
	if out != want {
		t.Errorf("intents:\n%s\nwant:\n%s", out, want)
	}
}

// esc while writing leaves the editor, even with the focus outside its
// text (a click on the page): it never clears the line's answer.
func TestEscLeavesTheEditorFirst(t *testing.T) {
	out := keysScript(t, `
import { intentOf } from './keys.js';
const page = { Things: [{ Key: 'q', Kind: 'ask', Stop: true }], Comments: [] };
const ui = { mode: 'editor', panel: false, cur: 'q', conn: 'live' };
console.log(JSON.stringify(intentOf({ key: 'Escape', target: { tagName: 'MAIN' } }, ui, page)));
`)
	if out != `{"do":"closeEditor"}` {
		t.Errorf("intent %s", out)
	}
}

// On the comments page l q esc go back to the report, as the terminal's
// (q never quits there; on the report it is a letter for the line);
// Tab is the browser's (the page is no dialog that keeps the focus); esc
// while writing on it leaves the editor first, never the page.
func TestCommentsPageKeys(t *testing.T) {
	out := keysScript(t, `
import { intentOf } from './keys.js';
const page = { Things: [{ Key: 'q', Kind: 'item', Stop: true }], Comments: [{ N: 1, Text: 'a' }] };
const ui = (o) => ({ mode: 'comments', panel: true, cur: '#l:1', conn: 'live', ...o });
const of = (key, u, target = {}) => JSON.stringify(intentOf({ key, target }, u, page));
console.log([
  of('l', ui({})),
  of('q', ui({})),
  of('Escape', ui({})),
  of('Tab', ui({})),
  of('Escape', ui({ mode: 'editor' }), { tagName: 'MAIN' }),
  of('q', ui({ mode: 'normal', panel: false, cur: 'q' })),
].join('\n'));
`)
	want := strings.Join([]string{`{"do":"closePanel"}`, `{"do":"closePanel"}`, `{"do":"closePanel"}`, `null`, `{"do":"closeEditor"}`, `{"do":"press","key":"q"}`}, "\n")
	if out != want {
		t.Errorf("intents:\n%s\nwant:\n%s", out, want)
	}
}

// While the editor is open with the focus out of its text (a click on the
// page), l and q wait for it, as esc, ← 報告 and the bar's button do: the
// page never goes with the editor silently closing.
func TestLQWaitForTheEditor(t *testing.T) {
	out := keysScript(t, `
import { intentOf } from './keys.js';
const page = { Things: [{ Key: 'q', Kind: 'item', Stop: true }], Comments: [{ N: 1, Text: 'a' }] };
const ui = (o) => ({ mode: 'editor', panel: true, cur: '#l:1', conn: 'live', ...o });
const of = (key, u) => JSON.stringify(intentOf({ key, target: { tagName: 'H1' } }, u, page));
console.log([
  of('l', ui({})),
  of('q', ui({})),
  of('l', ui({ panel: false, cur: 'q' })),
].join('\n'));
`)
	want := strings.Join([]string{`{"do":"none"}`, `{"do":"none"}`, `{"do":"none"}`}, "\n")
	if out != want {
		t.Errorf("intents:\n%s\nwant:\n%s", out, want)
	}
}

// The ? list names the way to the comments page as the bar shows it.
func TestHelpNamesTheBarsButton(t *testing.T) {
	b, err := staticFS.ReadFile("static/layers/help.js")
	if err != nil {
		t.Fatal(err)
	}
	if s := string(b); strings.Contains(s, "コメント N →") || !strings.Contains(s, "「l コメント N」") {
		t.Error("help.js does not name the bar's l コメント N")
	}
}

// G goes to the report's last line (never the server's guard), g g to
// its first: the pinned notices are not among them. g waits even with no
// place, link or back (for g g); an empty comments page has no edge.
func TestEdgeKeys(t *testing.T) {
	out := keysScript(t, `
import { intentOf } from './keys.js';
import { canGoto, edgeKey } from './state.js';
const page = {
  Notices: [{ Key: 'n', Kind: 'notice', Stop: true }],
  Things: [{ Key: 't', Kind: 'title', Stop: true }, { Key: 'a', Kind: 'item', Stop: true }, { Key: 'b', Kind: 'item', Stop: true }],
  Comments: [],
};
const ui = (o) => ({ mode: 'normal', panel: false, cur: 'a', conn: 'live', back: [], ...o });
const of = (k, u) => JSON.stringify(intentOf({ key: k, target: {} }, u, page));
console.log([
  of('G', ui({})),
  JSON.stringify(intentOf({ key: 'g', target: {} }, ui({ mode: 'goto', gotoAt: 0 }), { ...page, TopWithin: 500 }, 100)),
  of('G', ui({ panel: true, mode: 'comments', cur: '#l:1' })),
  String(canGoto(ui({}), page)),
  String(canGoto(ui({}), { Things: [] })),
  edgeKey(page, ui({}), -1),
  edgeKey(page, ui({}), 1),
  JSON.stringify(edgeKey(page, ui({ panel: true }), 1)),
].join('\n'));
`)
	want := strings.Join([]string{`{"do":"edge","d":1}`, `{"do":"goto","key":"g"}`, `null`, `true`, `false`, `t`, `b`, `""`}, "\n")
	if out != want {
		t.Errorf("intents:\n%s\nwant:\n%s", out, want)
	}
}

// enter on a link out in the contents (an <a>, reached with Tab) is the
// link's own: it opens it, and does not open or close the row.
func TestEnterOnALinkOpensIt(t *testing.T) {
	out := keysScript(t, `
import { intentOf } from './keys.js';
const page = { Things: [{ Key: 'i', Kind: 'item', Stop: true }], Comments: [] };
const ui = { mode: 'normal', panel: false, cur: 'i', conn: 'live' };
const of = (target) => JSON.stringify(intentOf({ key: 'Enter', target }, ui, page));
console.log([of({ tagName: 'A' }), of({})].join('\n'));
`)
	if want := "null\n" + `{"do":"toggle"}`; out != want {
		t.Errorf("intents:\n%s\nwant:\n%s", out, want)
	}
}

// g g goes to the top only when the second g comes within TopWithin of the
// first (at it exactly too); a later g leaves (late), letters, digits and
// - are the same at any time, and the bar's g 先頭 goes once it has
// passed (受け入れの表 A2 A3 A5 A9-A15 A18 A21). The time is given: no
// sleep.
func TestTopWithin(t *testing.T) {
	out := keysScript(t, `
import { intentOf } from './keys.js';
import { startGoto, endGoto, topLeft, topRunOut } from './state.js';
const page = {
  Things: [{ Key: 't', Kind: 'title', Stop: true }, { Key: 'a', Kind: 'item', Stop: true }],
  Comments: [], TopWithin: 500,
};
const ui = startGoto({ mode: 'normal', panel: false, cur: 'a', conn: 'live', back: [] }, page, 1000);
const of = (k, at, u = ui) => JSON.stringify(intentOf({ key: k, target: {} }, u, page, at));
console.log([
  ui.mode + ' ' + ui.gotoAt,
  of('g', 1000), of('g', 1499), of('g', 1500), of('g', 1501), of('g', 9000),
  of('a', 9000), of('1', 9000), of('-', 9000), of('Escape', 9000), of('G', 9000), of('j', 9000),
  topLeft(ui, page, 1000), topLeft(ui, page, 1500), topLeft(ui, page, 1501),
  topLeft(topRunOut(ui), page, 1000),
  of('g', 1000, topRunOut(ui)),
  JSON.stringify(topRunOut({ mode: 'normal' })),
  JSON.stringify([endGoto(topRunOut(ui)).mode, endGoto(topRunOut(ui)).topGone, endGoto(ui).gotoAt]),
  startGoto(endGoto(ui), page, 5000).gotoAt,
  topLeft(endGoto(ui), page, 1000),
].join('\n'));
`)
	want := strings.Join([]string{
		"goto 1000",
		`{"do":"goto","key":"g"}`, `{"do":"goto","key":"g"}`, `{"do":"goto","key":"g"}`,
		`{"do":"goto","key":"g","late":true}`, `{"do":"goto","key":"g","late":true}`,
		`{"do":"goto","key":"a"}`, `{"do":"goto","key":"1"}`, `{"do":"goto","key":"-"}`,
		`{"do":"goto","key":"Escape"}`, `{"do":"goto","key":"G"}`, `{"do":"goto","key":"j"}`,
		"501", "1", "0",
		"0",
		`{"do":"goto","key":"g","late":true}`,
		`{"mode":"normal"}`,
		`["normal",false,null]`,
		"5000",
		"0",
	}, "\n")
	if out != want {
		t.Errorf("got:\n%s\nwant:\n%s", out, want)
	}
}

// The page is given the terminal's time for g g (page.TopWithin), one
// value for both (E6 A24).
func TestTopWithinGiven(t *testing.T) {
	f := setup(t)
	resp := f.req("GET", f.base+"/api/page", nil, nil)
	var p struct{ TopWithin int64 }
	if err := json.NewDecoder(resp.Body).Decode(&p); err != nil {
		t.Fatal(err)
	}
	if p.TopWithin != page.TopWithin.Milliseconds() || p.TopWithin != 500 {
		t.Fatalf("TopWithin %d, want %d", p.TopWithin, page.TopWithin.Milliseconds())
	}
}

// A rewrite of the report while g waits leaves goto mode and says so;
// a page that came for anything else (the same report) keeps it, and so
// does a rewrite out of goto mode (A19).
func TestRewriteLeavesGoto(t *testing.T) {
	out := keysScript(t, `
import { rewritten, startGoto } from './state.js';
const page = (sum) => ({ Things: [{ Key: 't', Kind: 'title', Stop: true }], Comments: [], TopWithin: 500, ReportSum: sum });
const ui = startGoto({ mode: 'normal', panel: false, cur: 't', conn: 'live', back: [] }, page('a'), 1000);
const of = (u, p, n) => { const r = rewritten(u, p, n); return r.ui.mode + ' ' + r.moved + ' ' + r.ui.gotoAt; };
console.log([
  of(ui, page('a'), page('b')),
  of(ui, page('a'), page('a')),
  of({ ...ui, mode: 'normal' }, page('a'), page('b')),
  of(ui, null, page('b')),
].join('\n'));
`)
	want := "normal true null\ngoto false 1000\nnormal false 1000\ngoto false 1000"
	if out != want {
		t.Errorf("got:\n%s\nwant:\n%s", out, want)
	}
}

func TestFilteredCommentMotionKeys(t *testing.T) {
	keysScript(t, `
import assert from 'node:assert/strict';
import { intentOf } from './keys.js';
import * as S from './state.js';
const page = {
  TopWithin: 500, Comments: [{N: 4}, {N: 2}, {N: 1, Finished: true}, {N: 3, Finished: true}],
  Found: {Query: 'match', N: [4, 1, 3]}, Jumps: [{Letter: 'a', Key: 'row'}]
};
const ui = { ...S.initial(), mode: 'comments', panel: true, cur: '#l:1', find: 'match', back: [{cur:'row'}] };
const press = (key, u, at, target = {}) => intentOf({key, target}, u, page, at);
const pending = S.startGoto(ui, page, 1000);
assert.equal(pending.mode, 'goto');
assert.equal(press('Shift', pending, 1100), null);
assert.deepEqual(press('G', ui), {do:'edge', d:1});
assert.deepEqual(press('o', ui), {do:'toggle'});
assert.equal(S.edgeKey(page, ui, -1), '#l:4');
assert.equal(S.edgeKey(page, ui, 1), '#l:3');
for (const t of [1499, 1500]) assert.deepEqual(press('g', pending, t), {do:'commentGoto', act:'top'});
assert.deepEqual(press('g', pending, 1501), {do:'commentGoto', act:'endGoto'});
assert.deepEqual(press('o', S.topRunOut(pending), 2000), {do:'commentGoto', act:'go'});
for (const k of ['Escape', '/', 'G', 'a', '1', '-', 'e', 'x', 'j']) {
  assert.deepEqual(press(k, pending, 1200), {do:'commentGoto', act:'endGoto'});
}
assert.equal(S.endGoto(pending).find, 'match');
for (const k of ['g','G','o']) assert.equal(press(k, ui, 1100, {tagName:'INPUT'}), null);
page.Found.N = [];
assert.equal(S.canGoto(ui, page), false);
assert.equal(S.edgeKey(page, ui, 1), '');
`)
}

func TestCommentRetractConfirmation(t *testing.T) {
	f := setup(t)
	f.page("tab1")
	if r := f.act("tab1", Act{Action: "comment", Text: "test comment"}); !r.OK {
		t.Fatalf("create comment: %+v", r)
	}
	a := Act{Action: "retract", N: 1, Cur: Cur{How: "app", Ago: 399, At: 100}}
	for _, at := range []float64{100, 250} {
		a.Cur.At = at
		if r := f.act("tab1", a); r.OK || r.Message != page.MsgSettlingRetract {
			t.Fatalf("first x for placement %v: %+v", at, r)
		}
	}
	if r := f.act("tab1", a); !r.OK || r.Message != page.MsgRetracted {
		t.Fatalf("confirmed x: %+v", r)
	}
}

// y copies the code of the cursor's line (on the report only): with
// more than one piece the page waits (copy), the next key picks by its
// letter (any other leaves), and a rewrite of the report leaves it. The
// pieces are the server's (page.CodesOf), what a row holds only while it
// is open.
func TestYCopies(t *testing.T) {
	g := newGBoard(t, "y", "<Item id=\"many\">`a` と `b`\n  <Code>\n  x\n  \ty\n  </Code>\n</Item>\n", true)
	pj, _ := json.Marshal(g.b.Page(false))
	out := keysScript(t, `
import { intentOf } from './keys.js';
import { codesOf, startCopy, rewritten } from './state.js';
const page = `+string(pj)+`;
const ui = (o) => ({ mode: 'normal', panel: false, cur: 'many', conn: 'live', open: {}, ...o });
const of = (k, u) => JSON.stringify(intentOf({ key: k, target: {} }, u, page));
const cs = (u) => codesOf(u, page).map((c) => c.Letter + ':' + JSON.stringify(c.Text)).join(' ');
const r = rewritten(startCopy(ui({})), { ...page, ReportSum: 'x' }, { ...page, ReportSum: 'y' });
console.log([
  of('y', ui({})),
  of('y', ui({ panel: true, mode: 'comments', cur: '#l:1' })),
  of('b', ui({ mode: 'copy' })),
  of('Escape', ui({ mode: 'copy' })),
  of('Shift', ui({ mode: 'copy' })),
  cs(ui({})),
  cs(ui({ open: { many: true } })),
  r.ui.mode + ' ' + r.moved,
].join('\n'));
`)
	want := strings.Join([]string{`{"do":"copy"}`, `null`, `{"do":"copyPick","key":"b"}`, `{"do":"copyPick","key":"Escape"}`, `null`,
		`a:"a" b:"b"`, `a:"a" b:"b" c:"x\n\ty"`, `normal true`}, "\n")
	if out != want {
		t.Errorf("got:\n%s\nwant:\n%s", out, want)
	}
}
