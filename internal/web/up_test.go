package web

import (
	"strings"
	"testing"
)

const upSrc = `<Title>題</Title>

<Section title="節">
  <Item id="it" state="doing">項目
    - 外の行
      - 入れ子の行
    - 次の外の行
  </Item>
  - 節の箇条
    - 節の入れ子
  <Fold id="fd" title="畳み">
    <Item id="in">畳みの中の項目</Item>
  </Fold>
</Section>
`

// upKey is the line [ goes to, the same as the terminal's: the list line a
// nested one is under, the Item holding a line, the Fold or Section a line
// is in; none from a heading or the title.
func TestWebUpKey(t *testing.T) {
	f := setupWith(t, upSrc)
	p := f.get(false)
	out := keysScript(t, `
import { navKeys, upKey } from './state.js';
const page = `+string(p.raw)+`;
const ui = { cur: '', panel: false, open: { it: true, fd: true } };
const text = (k) => k || '-';
console.log(navKeys(page, ui).map((k) => text(k) + '>' + text(upKey(page, { ...ui, cur: k }))).join('\n'));
`)
	want := strings.Join([]string{
		"t1:題>-", "h1:節>-", "it>h1:節", "it/-1:外の行>it", "it/-1:外の行/-1:入れ子の行>it/-1:外の行",
		"it/-1:次の外の行>it", "-1:節の箇条>h1:節", "-1:節の箇条/-1:節の入れ子>-1:節の箇条", "fd>h1:節", "in>fd",
	}, "\n")
	if out != want {
		t.Errorf("up keys:\n%s\nwant:\n%s", out, want)
	}
}

// [ is the page's own (up) on the report, nothing on the comments page,
// and not the page's while writing.
func TestWebUpIntent(t *testing.T) {
	out := keysScript(t, `
import { intentOf } from './keys.js';
const page = { Things: [], Comments: [] };
const ui = (o) => ({ mode: 'normal', panel: false, cur: '', conn: 'live', ...o });
const of = (u, target = {}) => JSON.stringify(intentOf({ key: '[', target }, u, page));
console.log([
  of(ui({})),
  of(ui({ panel: true, mode: 'comments', cur: '#l:1' })),
  of(ui({ mode: 'editor' }), { tagName: 'TEXTAREA' }),
  JSON.stringify(intentOf({ key: '「', target: {} }, ui({}), page)),
].join('\n'));
`)
	want := strings.Join([]string{`{"do":"up"}`, `{"do":"none"}`, `null`, `{"do":"up"}`}, "\n")
	if out != want {
		t.Errorf("intents:\n%s\nwant:\n%s", out, want)
	}
}
