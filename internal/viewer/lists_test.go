package viewer

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/qawatake/pitboard/internal/board"
	"github.com/qawatake/pitboard/internal/report"
)

const listsReport = `<Item id="tight">短い箇条
  - いち
  - に
  - さん
</Item>
<Item id="loose">長い箇条
  - いち
  - 四十の幅では折り返すが八十なら一行に収まる長さ
  - さん
</Item>
<Item id="def">頭の語
  - **理由**: これは頭の語のある行で、とても長いので、狭い幅では頭の語だけを一行に置き、中身をその下に一段下げて続ける
  - **短い**: 一行
</Item>
`

func openAll(t *testing.T, w int) []string {
	t.Helper()
	st := testStore(t)
	os.WriteFile(st.ReportPath(), []byte(listsReport), 0o644)
	a := testApp(t, st)
	a.t.w, a.t.h = w, 80
	a.render()
	for _, id := range []string{"tight", "loose", "def"} {
		a.top().open[id] = true
	}
	_ = strings.TrimSpace
	ls, _ := screen(t, a)
	return ls
}

// rowsBetween is the screen's rows from the one holding from up to the
// one holding to.
func rowsBetween(ls []string, from, to string) []string {
	start := -1
	for i, l := range ls {
		if start < 0 && strings.Contains(l, from) {
			start = i
		}
		if start >= 0 && strings.Contains(l, to) {
			return ls[start : i+1]
		}
	}
	return nil
}

// FIX19: a list is loose (a blank row between all its lines) when any
// of its lines wraps at the width drawn; otherwise tight.
func TestLooseLists(t *testing.T) {
	for _, c := range []struct {
		w     int
		loose bool
	}{{40, true}, {80, false}, {120, false}} {
		ls := openAll(t, c.w)
		tight := rowsBetween(ls, "· いち", "· さん")
		if len(tight) != 3 {
			t.Errorf("width %d: the tight list is %d rows: %q", c.w, len(tight), tight)
		}
		loose := rowsBetween(ls, "長い箇条", "· さん")
		blank := 0
		for _, l := range loose {
			if strings.TrimSpace(l) == "" {
				blank++
			}
		}
		if (blank >= 2) != c.loose {
			t.Errorf("width %d: loose %v, rows %q", c.w, c.loose, loose)
		}
	}
}

// FIX19: "**head**: body" stays run-in when it fits one row, else the
// head goes alone on its row and the body one step in under it.
func TestHeadWordLayout(t *testing.T) {
	ls := openAll(t, 60)
	var head, body string
	for i, l := range ls {
		if strings.Contains(l, "· 理由") {
			head, body = l, ls[i+1]
		}
	}
	if head == "" || strings.Contains(head, "理由:") || strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(head), "·")) != "理由" {
		t.Fatalf("head row %q", head)
	}
	if strings.Index(body, "これは") <= strings.Index(head, "理由") {
		t.Errorf("body not one step in: %q / %q", head, body)
	}
	if !strings.Contains(strings.Join(ls, "\n"), "短い: 一行") {
		t.Errorf("a short one is not run-in:\n%s", strings.Join(ls, "\n"))
	}
	// Measure: no list text runs past 72 columns of text on a wide screen.
	for _, l := range openAll(t, 200) {
		if strings.Contains(l, "これは") && width(strings.TrimRight(l, " ")) > 72+lgutter+2*markW+2 {
			t.Errorf("past the measure: %d %q", width(l), l)
		}
	}
}

// A head too long for one row wraps as the body does, never cut with …:
// its rows start at the head's own column (past the mark or number), the
// body one step in under them. What the person wrote on the line does not
// fit beside the full first row: it goes under the line and moves nothing.
func TestLongHeadWordWraps(t *testing.T) {
	const (
		head = "見出しがとても長くて一行にはとても収まらないときでも途中で切らずに最後の文字まで折り返して全部を読めるようにするための長い見出し"
		body = "本文はその下に一段下げて置く"
	)
	for _, c := range []struct {
		name, src, mark string
		col             int // where the head starts, past the gutter
	}{
		{"bullet", "- **" + head + "**: " + body, "·", 6},
		{"number", "10. **" + head + "**: " + body, "10.", 8},
		{"paragraph", "**" + head + "**: " + body, "", 4},
	} {
		for _, w := range []int{24, 50, 80, 200} {
			st := testStore(t)
			os.WriteFile(st.ReportPath(), []byte("<Item id=\"a\">項目\n  "+c.src+"\n</Item>\n"), 0o644)
			a := testApp(t, st)
			a.t.w, a.t.h = w, 60
			wait(t, time.Hour)
			pv := a.top()
			pv.open["a"] = true
			layout := func() []string {
				var out []string
				for _, l := range rowsText(a) {
					// Only the row 未送信 has to itself is left out: a blank
					// row more or less is a change.
					if s := stripRight(l, "未送信"); s != "" || !strings.Contains(l, "未送信") {
						out = append(out, s)
					}
				}
				return out
			}
			ls := layout()
			from := rowOf(ls, "見出しが")
			if from < 0 {
				t.Fatalf("%s %d: no head:\n%s", c.name, w, strings.Join(ls, "\n"))
			}
			// The head's rows, then the body's, by the column they start at.
			var gotHead, gotBody string
			headRows := 0
			line := ls[from:]
			for line[len(line)-1] == "" { // the page's end
				line = line[:len(line)-1]
			}
			for i, l := range line {
				if i == 0 && c.mark != "" {
					l = strings.Replace(l, c.mark, strings.Repeat(" ", width(c.mark)), 1)
				}
				txt := strings.TrimLeft(l, " ")
				switch col := len(l) - len(txt) - lgutter; {
				case col == c.col && gotBody == "":
					gotHead += txt
					headRows++
				case col == c.col+markW:
					gotBody += txt
				default:
					t.Errorf("%s %d: row %q starts at column %d", c.name, w, l, col)
				}
			}
			if gotHead != head || gotBody != body || headRows < 2 {
				t.Errorf("%s %d: head %q (%d rows), body %q:\n%s", c.name, w, gotHead, headRows, gotBody, strings.Join(ls, "\n"))
			}

			report.WalkDeep(pv.Nodes, func(n *report.Node) {
				if strings.Contains(n.Text, head) {
					st.Append(board.Event{Op: "thought", ID: report.Target(n), Text: "c"})
				}
			})
			a.loadEvents()
			var last string
			for _, l := range rowsText(a) {
				if strings.TrimSpace(l) != "" {
					last = l
				}
			}
			if strings.TrimSpace(last) != "未送信" {
				t.Errorf("%s %d: 未送信 is not under the line:\n%s", c.name, w, strings.Join(rowsText(a), "\n"))
			}
			if got := layout(); strings.Join(got, "\n") != strings.Join(ls, "\n") {
				t.Errorf("%s %d: a comment changes the layout:\n%s\nwant:\n%s", c.name, w, strings.Join(got, "\n"), strings.Join(ls, "\n"))
			}
		}
	}
}

// A head whose first row ends short (a long word goes to the next one) has
// what the person wrote at the end of that row: the room beside it counts,
// not the whole head's width.
func TestRightEndBesideAWrappedHead(t *testing.T) {
	st := testStore(t)
	word := strings.Repeat("x", 36)
	os.WriteFile(st.ReportPath(), []byte("<Section title=\"節\">\n- **前置き "+word+"**: 本文はその下に置く\n</Section>\n"), 0o644)
	a := testApp(t, st)
	a.t.w = 50
	wait(t, time.Hour)
	report.WalkDeep(a.top().Nodes, func(n *report.Node) {
		if strings.Contains(n.Text, word) {
			st.Append(board.Event{Op: "thought", ID: report.Target(n), Text: "c"})
		}
	})
	a.loadEvents()
	ls := rowsText(a)
	i := rowOf(ls, "前置き")
	if i < 0 || strings.Contains(ls[i], "x") || strings.TrimSpace(ls[i+1]) != word {
		t.Fatalf("the word is not on the head's second row:\n%s", strings.Join(ls, "\n"))
	}
	if !strings.HasSuffix(ls[i], "未送信") {
		t.Errorf("no 未送信 at the end of the head's first row:\n%s", strings.Join(ls, "\n"))
	}
}

// Moving onto a line whose head wraps, on a low screen, brings all of it
// into view: the rest of the head and the body.
func TestWrappedHeadComesIntoView(t *testing.T) {
	st := testStore(t)
	fill := strings.Repeat("- 埋め草\n", 12)
	os.WriteFile(st.ReportPath(), []byte("<Section title=\"節\">\n"+fill+
		"- **頭の始まり"+strings.Repeat("長い見出し", 22)+"頭の終わり**: 本文の始まり"+strings.Repeat("長い本文", 6)+"本文の終わり\n"+fill+"</Section>\n"), 0o644)
	a := testApp(t, st)
	a.t.w, a.t.h = 50, 16
	pv := a.top()
	screen(t, a)
	for range 40 {
		a.handle(key{r: 'j'})
		ls, _ := screen(t, a)
		i := rowOf(ls, "頭の始まり")
		if i < 0 || !strings.HasPrefix(ls[i], ">") {
			continue
		}
		for _, s := range []string{"頭の終わり", "本文の始まり", "本文の終わり"} {
			if rowOf(ls, s) < 0 {
				t.Errorf("%q is not on the screen with the cursor on its line (top %d):\n%s", s, pv.top, strings.Join(ls, "\n"))
			}
		}
		return
	}
	t.Fatal("j never came to the line")
}
