package viewer

import (
	"os"
	"testing"
)

const upReport = `<Title>題</Title>

<Section title="節">
  <Item id="it" state="doing">項目
    - 外の行
      - 入れ子の行
        - もっと深い行
    - 次の外の行
  </Item>
  - 節の箇条
    - 節の入れ子
  <Fold id="fd" title="畳み">
    <Item id="in">畳みの中の項目</Item>
  </Fold>
</Section>
`

// upOf is the line one level up: the list line a nested one is under, the
// Item whose contents hold a line, the Fold or Section a line is in; none
// from a Section's heading or the title.
func TestUpOf(t *testing.T) {
	st := testStore(t)
	os.WriteFile(st.ReportPath(), []byte(upReport), 0o644)
	a := testApp(t, st)
	a.t.w, a.t.h = 80, 40
	pv := a.top()
	a.render()
	keyOf := func(text string) string {
		for _, k := range pv.navKeys() {
			if n := pv.nodeAt(k); n != nil && n.Text == text {
				return k
			}
		}
		t.Fatalf("no line %q among %v", text, pv.navKeys())
		return ""
	}
	pv.open[keyOf("項目")] = true
	pv.open[keyOf("畳み")] = true
	for _, c := range []struct{ from, to string }{
		{"もっと深い行", "入れ子の行"},
		{"入れ子の行", "外の行"},
		{"外の行", "項目"},
		{"次の外の行", "項目"},
		{"項目", "節"},
		{"節の入れ子", "節の箇条"},
		{"節の箇条", "節"},
		{"畳みの中の項目", "畳み"},
		{"畳み", "節"},
	} {
		if got := pv.upOf(keyOf(c.from)); got != keyOf(c.to) {
			t.Errorf("up of %q: %q, want %q", c.from, got, keyOf(c.to))
		}
	}
	for _, top := range []string{"節", "題"} {
		if got := pv.upOf(keyOf(top)); got != "" {
			t.Errorf("up of %q: %q, want none", top, got)
		}
	}
}

// [ moves the cursor one level up each press, not remembered for g -; on
// a Section's heading it stays and says so.
func TestUpKey(t *testing.T) {
	st := testStore(t)
	os.WriteFile(st.ReportPath(), []byte(upReport), 0o644)
	a := testApp(t, st)
	a.t.w, a.t.h = 80, 40
	pv := a.top()
	a.render()
	var deep string
	for _, k := range pv.navKeys() {
		if n := pv.nodeAt(k); n != nil && n.Text == "項目" {
			pv.open[k] = true
		}
	}
	for _, k := range pv.navKeys() {
		if n := pv.nodeAt(k); n != nil && n.Text == "もっと深い行" {
			deep = k
		}
	}
	pv.cur = deep
	a.render()
	var got []string
	for range 5 {
		a.handle(key{r: '['})
		a.render()
		got = append(got, pv.nodeAt(pv.cur).Text)
	}
	want := []string{"入れ子の行", "外の行", "項目", "節", "節"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("[ x5: %v, want %v", got, want)
		}
	}
	if a.msg != "これより上の段はありません" {
		t.Errorf("msg %q", a.msg)
	}
	if len(pv.back) != 0 {
		t.Errorf("[ was remembered for g -: %v", pv.back)
	}
}
