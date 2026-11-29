package viewer

import (
	"os"
	"strings"
	"testing"
	"time"
)

var editorPosReport = "<Title>題の行</Title>\n\n<Section title=\"節の見出し\">\n段落の行。\n\n" +
	"長い段落" + strings.Repeat("の文", 60) + "おわり。\n\n" +
	"```\nコードの行\nコードの二行目\n```\n\n" +
	"<Item id=\"a\">項目\n  中身の段落\n  - 中身の箇条\n  - 次の箇条\n</Item>\n</Section>\n"

// c on a line of text (the title, a heading, a paragraph, code, a line of
// an opened Item) opens the editor right under that line, as on an Item:
// not halfway down the screen.
func TestEditorUnderALineOfText(t *testing.T) {
	cases := []struct{ key, first, last string }{
		{"t1:題の行", "題の行", "題の行"},
		{"h1:節の見出し", "節の見出し", "節の見出し"},
		{"p1:段落の行。", "段落の行。", "段落の行。"},
		{"", "長い段落", "おわり。"},
		{"", "コードの行", "コードの二行目"},
		{"a/p1:中身の段落", "中身の段落", "中身の段落"},
		{"a/-1:中身の箇条", "中身の箇条", "中身の箇条"},
	}
	for _, c := range cases {
		st := testStore(t)
		os.WriteFile(st.ReportPath(), []byte(editorPosReport), 0o644)
		a := testApp(t, st)
		a.t.w, a.t.h = 80, 40
		wait(t, time.Hour)
		pv := a.top()
		a.render()
		pv.open["a"] = true
		a.render()
		// To the line: by its key, or the stop whose first row holds first.
		for i := 0; ; i++ {
			if i > 50 {
				t.Fatalf("%s: never reached the line (cur %q)", c.first, pv.cur)
			}
			ls := rowsText(a)
			if r := rowOf(ls, c.first); r >= 0 && strings.HasPrefix(ls[r], ">") && (c.key == "" || pv.cur == c.key) {
				break
			}
			if i == 0 {
				for range 20 {
					a.handle(key{r: 'k'})
					a.render()
				}
				continue
			}
			a.handle(key{r: 'j'})
			a.render()
		}
		a.handle(key{r: 'c'})
		if a.in == nil {
			t.Fatalf("%s: c did not open the editor", c.first)
		}
		a.in.ed = newEdit("一")
		ls, _ := screen(t, a)
		line := rowOf(ls, c.last)
		if line < 0 || line+3 >= len(ls) {
			t.Fatalf("%s: line %d:\n%s", c.first, line, strings.Join(ls, "\n"))
		}
		if strings.TrimSpace(ls[line+1]) != "" || strings.Trim(ls[line+2], " ─") != "" || strings.TrimSpace(ls[line+3]) != "❯ 一" {
			t.Errorf("%s: the editor is not right under the line:\n%s", c.first, strings.Join(ls, "\n"))
		}
		a.handle(key{name: "esc"})
	}
}
