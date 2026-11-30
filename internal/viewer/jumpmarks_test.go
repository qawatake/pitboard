package viewer

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/qawatake/pitboard/internal/page"
)

// g also goes to the marked lines space walks through (SPEC.md: g で節へ
// 飛ぶ). The tests are named after the rows of the acceptance table (B*).

const jumpMarksReport = `<Notice id="n">お知らせ</Notice>
<Title>題</Title>

<Section title="あなたへ">
<Ask id="q">決める？
<Option key="a">はい</Option>
<Option key="b">いいえ</Option>
</Ask>
<Item id="w" wait="you" status="あなた待ち">待つ</Item>
<Item id="u" look="y">読む</Item>
<Item id="lk">中に Look
<Look>
- 一
- 二
- 三
</Look>
</Item>
<Item id="plain">ふつう</Item>
</Section>

<Fold title="束" look="y">
<Item id="f1">中</Item>
<Fold title="内">
<Ask id="deep">深い？
<Option key="a">はい</Option>
<Option key="b">いいえ</Option>
</Ask>
</Fold>
</Fold>

<Section title="後">
<Item id="z">z</Item>
</Section>
`

func jumpMarksApp(t *testing.T, src string) (*app, *view) {
	t.Helper()
	st := testStore(t)
	os.WriteFile(st.ReportPath(), []byte(src), 0o644)
	a := testApp(t, st)
	a.t.w, a.t.h = 80, 30
	a.render()
	return a, a.top()
}

// jumpNames is each place as "letter title (line)".
func jumpNames(ts []page.Jump) []string {
	var out []string
	for i, j := range ts {
		l := ""
		if i < page.MaxJumps {
			l = jumpLetter(i)
		}
		s := l + " " + jumpTitle(j.Node)
		if j.Line {
			s += " *"
		}
		out = append(out, s)
	}
	return out
}

// flat is the list's lines as one.
func flat(s string) string { return reWrap.ReplaceAllString(strings.TrimSpace(s), "  ") }

var reWrap = regexp.MustCompile(`\s*\n\s*`)

// lookHead is the key of the first line of the Look in lk.
func lookHead(t *testing.T, a *app) string {
	t.Helper()
	for _, l := range a.b.Lines(false) {
		if l.Node.Wrap != nil {
			return l.Node.Key
		}
	}
	t.Fatal("no Look")
	return ""
}

// B5 B6 B10 B11: lettered from the top: the notice, the Section, the marked lines it holds (the Look
// once, after its closed Item), the Fold (unread itself: one letter), the
// marked line deep in it, the next Section. g is skipped.
func TestJumpMarksOrder(t *testing.T) {
	a, pv := jumpMarksApp(t, jumpMarksReport)
	a.t.w = 160
	got := jumpNames(a.jumpTargets(pv))
	want := []string{"a お知らせ", "b あなたへ", "c 決める？ *", "d 待つ *", "e 読む *", "f 中に Look *", "h 一 *", "i 束", "j 深い？ *", "k 後"}
	if !slices.Equal(got, want) {
		t.Fatalf("places\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// B2 B22-ish: the list names a marked line by its own title.
	a.handle(key{r: 'g'})
	hints := flat(plainLines(a.bottomLines(0)))
	if !strings.Contains(hints, "esc やめる  a お知らせ  b あなたへ  c 決める？  d 待つ  e 読む  f 中に Look  h 一  i 束  j 深い？  k 後") {
		t.Errorf("hints %q", hints)
	}
}

// B13 B14: after excluding parent-only jumps, marked lines match space (hidden ones only while
// H shows them, and then only when space goes there too).
func TestJumpMarksAreSpaces(t *testing.T) {
	a, pv := jumpMarksApp(t, jumpMarksReport)
	pv.cur = "u"
	wait(t, settleDelay)
	a.render()
	a.handle(key{r: 'x'}) // hide u
	a.render()
	for _, show := range []bool{false, true} {
		pv.showHidden = show
		var lines, space []string
		for _, j := range a.jumpTargets(pv) {
			if j.Line && !j.ClosedOnly {
				lines = append(lines, j.Node.Key)
			}
		}
		for _, l := range a.b.Lines(show) {
			if l.Mark != page.MarkNone || l.You {
				if l.Node.Key != "n" && l.Node.Key != "fold:1" {
					space = append(space, l.Node.Key)
				}
			}
		}
		if !slices.Equal(lines, space) {
			t.Errorf("showHidden %v: g %v, space %v", show, lines, space)
		}
		if slices.Contains(lines, "u") {
			t.Errorf("showHidden %v: a hidden line (no mark) has a letter", show)
		}
	}
}

// B2 B19: a letter goes to its marked line as space does: the cursor on
// it, in view (not scrolled to the top), the line settling, g - back.
// The letter is at the head of its row (the cursor's column).
func TestJumpMarkGoes(t *testing.T) {
	a, pv := jumpMarksApp(t, jumpMarksReport)
	start := pv.cur
	a.handle(key{r: 'g'})
	ls, _ := screen(t, a)
	if i := rowOf(ls, "決める？"); i < 0 || !strings.HasPrefix(ls[i], "c") {
		t.Errorf("no letter at the Ask:\n%s", strings.Join(ls, "\n"))
	}
	a.handle(key{r: 'c'})
	ls, _ = screen(t, a)
	if a.jumping || pv.cur != "q" || !pv.settling() {
		t.Fatalf("c: jumping %v cur %q settling %v", a.jumping, pv.cur, pv.settling())
	}
	if i := rowOf(ls, "あなたへ"); i < 0 {
		t.Errorf("scrolled the line to the top (space keeps the heading):\n%s", strings.Join(ls, "\n"))
	}
	a.handle(key{r: 'a'}) // the option, while settling: dropped
	if len(a.st.Events()) != 0 {
		t.Error("an option right after g was recorded")
	}
	a.handle(key{r: 'g'})
	a.handle(key{r: '-'})
	if pv.cur != start {
		t.Errorf("g -: cur %q, want %q", pv.cur, start)
	}
}

// B7 B8 B9: in a closed Item or Fold (nested too), the letter is only in
// the list; pressed, everything around the line opens.
func TestJumpMarkOpens(t *testing.T) {
	a, pv := jumpMarksApp(t, jumpMarksReport)
	head := lookHead(t, a)
	a.handle(key{r: 'g'})
	ls, _ := screen(t, a)
	for _, l := range ls {
		if strings.HasPrefix(l, "h") || strings.HasPrefix(l, "j") {
			t.Errorf("a letter on a closed line's row: %q", l)
		}
	}
	a.handle(key{r: 'f'})
	a.render()
	if pv.cur != "lk" || pv.open["lk"] || !pv.settling() {
		t.Fatalf("closed Item: cur %q open %v settling %v", pv.cur, pv.open["lk"], pv.settling())
	}
	a.handle(key{r: 'g'})
	a.handle(key{r: 'h'})
	a.render()
	if pv.cur != head || !pv.open["lk"] {
		t.Errorf("h: cur %q open %v", pv.cur, pv.open["lk"])
	}
	a.handle(key{r: 'g'})
	a.handle(key{r: 'i'})
	a.render()
	if pv.cur != "deep" || !pv.open["fold:1"] || !pv.open["fold:2"] {
		t.Errorf("i: cur %q open %v", pv.cur, pv.open)
	}
	// The Look's letter, open now, is on its first line.
	a.handle(key{r: 'g'})
	ls, _ = screen(t, a)
	if i := rowOf(ls, "一"); i < 0 || !strings.HasPrefix(ls[i], "f") {
		t.Errorf("no letter on the Look's first line:\n%s", strings.Join(ls, "\n"))
	}
	// h: the Fold itself (its own mark too): its row, not opened anew.
	a.handle(key{r: 'h'})
	if pv.cur != "fold:1" {
		t.Errorf("h: cur %q", pv.cur)
	}
}

func TestJumpMarkedItemWithLook(t *testing.T) {
	for _, attr := range []string{`look="y"`, `wait="you"`} {
		a, pv := jumpMarksApp(t, `<Item id="lk" `+attr+`>項目
<Look>
- 一
- 二
</Look>
</Item>
`)
		for _, open := range []bool{false, true} {
			pv.open["lk"] = open
			got := jumpNames(a.jumpTargets(pv))
			if !slices.Equal(got, []string{"a 項目 *", "b 一 *"}) {
				t.Errorf("%s open=%t: %v", attr, open, got)
			}
		}
	}
}

// Only a visible, closed parent gains a letter from its children. Its
// letter still works if its mark is read while the list is open.
func TestJumpClosedParent(t *testing.T) {
	a, pv := jumpMarksApp(t, jumpMarksReport)
	pv.open["fold:1"] = true
	a.render()
	a.handle(key{r: 'g'})
	if !slices.Contains(jumpNames(a.jumpTo), "j 内 *") {
		t.Fatalf("places: %v", jumpNames(a.jumpTo))
	}
	a.handle(key{r: 'j'})
	if pv.cur != "fold:2" || pv.open["fold:2"] {
		t.Fatalf("inner Fold: cur %q open %v", pv.cur, pv.open)
	}
	a.handle(key{r: 'g'})
	item := pv.nodeAt("lk")
	a.b.MarkViewed(a.b.UnreadIn(item)...)
	if a.b.MarkOf(item) != page.MarkNone {
		t.Fatal("the closed Item still shows a mark")
	}
	a.handle(key{r: 'f'})
	if pv.cur != "lk" || pv.open["lk"] {
		t.Errorf("read since g: cur %q open %v", pv.cur, pv.open)
	}
}

// B20: the letters stay what they were given: a mark read meanwhile (by
// another viewer) still goes to its line.
func TestJumpMarkGoneStillGoes(t *testing.T) {
	a, pv := jumpMarksApp(t, jumpMarksReport)
	a.handle(key{r: 'g'})
	a.b.MarkViewed(pv.nodeAt("u"))
	a.render()
	if slices.Contains(jumpNames(a.jumpTargets(pv)), "e 読む *") {
		t.Fatal("the mark was not read")
	}
	a.handle(key{r: 'e'})
	if pv.cur != "u" {
		t.Errorf("e: cur %q", pv.cur)
	}
}

// B21: the cursor on a marked line with a jump: its letter in the >
// column, the digit before the jump's text, apart.
func TestJumpMarkWithDigit(t *testing.T) {
	a, pv := jumpMarksApp(t, `<Title>t</Title>
<Item id="u" look="y">[行く](#z) ところ</Item>
<Item id="z">z</Item>
`)
	pv.cur = "u"
	a.render()
	a.handle(key{r: 'g'})
	ls, _ := screen(t, a)
	i := rowOf(ls, "行く")
	if i < 0 || !strings.HasPrefix(ls[i], "a") || !strings.Contains(ls[i], "1行く") {
		t.Errorf("letter and digit:\n%s", strings.Join(ls, "\n"))
	}
}

// B22 B25: one marked line and nothing else: g 飛ぶ in the hints, and
// the list "esc やめる  a <title>  g 先頭".
func TestJumpOnlyMark(t *testing.T) {
	a, _ := jumpMarksApp(t, "<Item id=\"u\" look=\"y\">読む</Item>\n<Item id=\"z\">z</Item>\n")
	if s := plainLines(a.bottom()); !strings.Contains(s, "g 飛ぶ") {
		t.Errorf("hints %q", s)
	}
	a.handle(key{r: 'g'})
	if s := plainLines(a.bottomLines(0)); !strings.Contains(s, "esc やめる  a 読む  g 先頭") {
		t.Errorf("list %q", s)
	}
}

// B15 B16 B17 B18: 25 places use every letter and no "… +N"; past 25,
// no letter (g cannot go there) and "… +N" counts them, with those left
// out of a narrow list; a letter left out of the list still works.
func TestJumpMarksPast25(t *testing.T) {
	marked := func(n int) string {
		var b strings.Builder
		for i := range 20 {
			fmt.Fprintf(&b, "<Section title=\"節%d\">\n<Item id=\"i%d\">項目</Item>\n</Section>\n\n", i, i)
		}
		for i := range n {
			fmt.Fprintf(&b, "<Item id=\"m%d\" look=\"y\">印%d</Item>\n", i, i)
		}
		return b.String()
	}
	// lettered is how many letters the list shows, and its "… +N".
	lettered := func(s string) (int, string) {
		n := 0
		for i := range page.MaxJumps {
			if strings.Contains(" "+s, " "+jumpLetter(i)+" ") {
				n++
			}
		}
		more := ""
		if i := strings.Index(s, "… +"); i >= 0 {
			more = strings.Fields(s[i:])[1]
		}
		return n, more
	}
	a, pv := jumpMarksApp(t, marked(5))
	if n := len(a.jumpTargets(pv)); n != 25 {
		t.Fatalf("%d places", n)
	}
	a.handle(key{r: 'g'})
	s := flat(plainLines(a.bottomLines(0)))
	if n, more := lettered(s); n != 25 || more != "" || !strings.Contains(s, "z 印4") {
		t.Errorf("25: %d %q: %q", n, more, s)
	}
	a.handle(key{r: 'z'})
	if pv.cur != "m4" {
		t.Errorf("z: cur %q", pv.cur)
	}

	a, pv = jumpMarksApp(t, marked(10))
	a.handle(key{r: 'g'})
	s = flat(plainLines(a.bottomLines(0)))
	if n, more := lettered(s); n != 25 || more != "+5" || !strings.Contains(s, "z 印4  … +5") {
		t.Errorf("30: %d %q: %q", n, more, s)
	}
	a.handle(key{name: "esc"})
	// Narrow: the list is cut, and its "… +N" counts both.
	a.t.w, a.t.h = 40, 24
	a.render()
	a.handle(key{r: 'g'})
	s = flat(plainLines(a.bottomLines(0)))
	if n, more := lettered(s); n >= 25 || more != fmt.Sprintf("+%d", 30-n) {
		t.Errorf("narrow: %d %q: %q", n, more, s)
	}
	a.handle(key{r: 'z'})
	if pv.cur != "m4" {
		t.Errorf("narrow z: cur %q", pv.cur)
	}
}
