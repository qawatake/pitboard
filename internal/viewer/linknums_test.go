package viewer

import (
	"os"
	"strconv"
	"strings"
	"testing"
)

// MixedLinksSrc is a board with every kind of stop holding links: the
// title, paragraphs (a "> " one too), "- " rows nested two deep, a
// numbered line and the line under it, an Item whose contents hold a
// paragraph, a list line and a numbered line, an Ask, a Door, and an
// Item and a "- " row in a Fold. Each link's text is its own. The web
// probe (scripts/web-probe.mjs, digits) walks the same board.
const MixedLinksSrc = `<Notice id="n1">お知らせ [N跳](#ask)</Notice>
<Title>題 [T跳](#ask)</Title>

<Section title="節">
段落 [P跳](#it) と https://e.com/para

> 引用 https://e.com/quote

- 行 https://e.com/r1
  - 子 https://e.com/r2 [R跳](#ask)
    - 孫 https://e.com/r3
1. 番号 https://e.com/na
   - 番号の子 https://e.com/nb [Jn](#ask)
<Item id="it">項目 [I1](https://e.com/i1)
  中身の段落 https://e.com/i2

  - 中身の箇条 [I3](#ask)
  1. 中身の番号 https://e.com/i4
</Item>
<Ask id="ask">問い [A1](https://e.com/a1)
  <Option key="a">はい</Option>
  <Option key="b">いいえ</Option>
</Ask>
<Door id="door" url="https://e.com/door">ドア</Door>
<Fold id="fo" title="折り">
  <Item id="fi">中の項目 https://e.com/f1
    中の中身 [F2](#door)
  </Item>
  - 中の行 https://e.com/f3
</Fold>
</Section>
`

// On every line the cursor stops at, with everything open, g draws the
// digit of each link of the cursor's row right before it, once, and no
// other digit: take the digits out again and the report is as it was
// without g.
func TestGDrawsEveryDigitOnEveryStop(t *testing.T) {
	st := testStore(t)
	os.WriteFile(st.ReportPath(), []byte(MixedLinksSrc), 0o644)
	a := testApp(t, st)
	a.t.w, a.t.h = 160, 80
	a.render()
	pv := a.top()
	for _, k := range []string{"n1", "it", "ask", "fo", "fi"} {
		pv.open[k] = true
	}
	a.render()
	stops := pv.navKeys()
	if len(stops) < 20 {
		t.Fatalf("only %d stops: %q", len(stops), stops)
	}
	// The report without the hint lines, and without the gutter's
	// first columns (where g puts its letters).
	body := func() string {
		ls, _ := screen(t, a)
		ls = ls[:len(ls)-4]
		for i, l := range ls {
			if r := []rune(l); len(r) > 2 {
				ls[i] = "  " + string(r[2:])
			}
		}
		return strings.Join(ls, "\n")
	}
	for _, k := range stops {
		pv.cur = k
		before := body()
		a.handle(key{r: 'g'})
		links := a.jumpLinks
		after := body()
		a.handle(key{name: "esc"})
		got := after
		for _, l := range links {
			d := strconv.Itoa(l.Num) + l.Text
			if n := strings.Count(after, d); n != 1 {
				t.Errorf("%s: %q drawn %d times\n%s", k, d, n, after)
				continue
			}
			got = strings.Replace(got, d, l.Text, 1)
		}
		if got != before {
			t.Errorf("%s: digits other than the row's %d links:\n%s\nwas\n%s", k, len(links), after, before)
		}
	}
}
