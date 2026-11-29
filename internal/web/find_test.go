package web

import (
	"encoding/json"
	"io"
	"net/url"
	"strings"
	"testing"

	"github.com/qawatake/pitboard/internal/board"
	"github.com/qawatake/pitboard/internal/page"
)

// The comments' search (/): the page asked with ?q= says what page's rule
// found (which comments, and where the words are); without words, nothing.
func TestPageFound(t *testing.T) {
	f := setup(t)
	f.st.Append(board.Event{Op: "thought", ID: "hook", Title: "hook を入れるか決める", Text: "Stop でいい？"})
	f.st.Append(board.Event{Op: "thought", Text: "aqua はどうしているか"})
	get := func(q string) PageJSON {
		t.Helper()
		resp := f.req("GET", "/api/page?q="+url.QueryEscape(q), nil, nil)
		var p PageJSON
		b, _ := io.ReadAll(resp.Body)
		if err := json.Unmarshal(b, &p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if p := get(""); p.Found != nil || p.Find.Key != "/" || p.Find.Word != page.WordFind || len(p.FoundKeys) != 2 || p.FoundKeys[1].Do != "unfind" || p.Words["noFound"] != page.MsgNoFound {
		t.Errorf("no words: found %+v find %+v keys %+v", p.Found, p.Find, p.FoundKeys)
	}
	p := get("ＨＯＯＫ")
	if p.Found == nil || len(p.Found.N) != 1 || p.Found.N[0] != 1 {
		t.Fatalf("found %+v", p.Found)
	}
	h := p.Found.Hits[1]
	if h == nil || len(h.About) != 2 || !h.About[0].Hit || h.About[0].Text != "hook" || len(h.Text) != 1 || h.Text[0].Hit {
		t.Errorf("hits %+v", h)
	}
	if p := get("zzz"); p.Found == nil || len(p.Found.N) != 0 {
		t.Errorf("none: %+v", p.Found)
	}
}

// / works on the comments page only (・ too: / with a Japanese input
// method on); esc there first shows every comment again when the list is
// narrowed; the comments listed are those found, and the cursor goes to the
// first of them when its comment is not.
func TestFindKeysAndState(t *testing.T) {
	out := keysScript(t, `
import { intentOf } from './keys.js';
import * as S from './state.js';
const page = { Things: [], Comments: [{ N: 3 }, { N: 2 }, { N: 1, Finished: true }], Found: { Query: 'x', N: [2, 1], Hits: {} } };
const ui = (o) => ({ ...S.initial(), conn: 'live', ...o });
const of = (k, u) => JSON.stringify(intentOf({ key: k, target: {} }, u, page));
const panel = { panel: true, mode: 'comments', cur: '#l:3' };
const lines = [
  of('/', ui({})),
  JSON.stringify(intentOf({ key: '/', target: {} }, ui(panel), { ...page, Comments: [] })),
  S.found(page, ui({ ...panel, find: 'x' })) !== null,
  S.found(page, ui({ ...panel, find: 'xy' })) === null && S.navKeys(page, ui({ ...panel, find: 'xy' })).length === 2,
  of('/', ui(panel)),
  of('・', ui(panel)),
  of('/', ui({ ...panel, mode: 'editor' })),
  of('Escape', ui(panel)),
  of('Escape', ui({ ...panel, find: 'x' })),
  of('Escape', ui({ ...panel, find: '  ' })),
  JSON.stringify(S.navKeys(page, ui(panel))),
  JSON.stringify(S.navKeys(page, ui({ ...panel, find: 'x' }))),
  S.placed(ui({ ...panel, find: 'x' }), page, 0).cur,
  S.placed(ui({ ...panel, find: 'x', cur: '#l:1' }), page, 0).cur,
  JSON.stringify(S.keepFind(ui({ ...panel, finding: true, find: ' ' }))).includes('"find":""'),
  S.dropFind(S.typed(S.openFind(ui(panel)), 'x')).cur + '|' + S.dropFind(S.typed(S.openFind(ui(panel)), 'x')).find,
];
console.log(lines.join('\n'));
`)
	want := strings.Join([]string{
		`{"do":"none"}`, `{"do":"none"}`, `true`, `true`, `{"do":"find"}`, `{"do":"find"}`, `{"do":"none"}`,
		`{"do":"closePanel"}`, `{"do":"unfind"}`, `{"do":"closePanel"}`,
		`["#l:3","#l:2","#l:1"]`, `["#l:2","#l:1"]`,
		`#l:2`, `#l:1`, `true`, `#l:3|`,
	}, "\n")
	if out != want {
		t.Errorf("got:\n%s\nwant:\n%s", out, want)
	}
}
