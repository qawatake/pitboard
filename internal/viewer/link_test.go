package viewer

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/qawatake/pitboard/internal/report"
)

func TestMidCut(t *testing.T) {
	for _, x := range []struct {
		s    string
		w    int
		want string
	}{
		{"docs/x.md", 20, "docs/x.md"},
		{"github.com/owner/repo/pull/1", 19, "github.co…po/pull/1"},
		{"日本語のとても長いパス/ファイル", 11, "日本…ァイル"},
	} {
		got := midCut(x.s, x.w)
		if got != x.want || width(got) > x.w {
			t.Errorf("midCut(%q, %d) = %q (%d cells), want %q", x.s, x.w, got, width(got), x.want)
		}
	}
}

const linkSrc = `<Title>題</Title>
<Section title="s">
<Item id="a">前</Item>
<Door id="u" url="https://example.com/owner/repo/pull/12345/files/and/more/and/more">PR</Door>
<Door id="p" path="docs/x.md">パス</Door>
</Section>
`

// g on a Door with a URL: the digit before its title, 1 ↗ in the list;
// the digit hands the URL to the OS (startOpen) and nothing moves, nor is
// it remembered for g -. A command that cannot start is said.
func TestDoorDigitOpensItsURL(t *testing.T) {
	st := testStore(t)
	os.WriteFile(st.ReportPath(), []byte(linkSrc), 0o644)
	a := testApp(t, st)
	a.render()
	pv := a.top()
	pv.cur = "u"
	var got []string
	prev := startOpen
	startOpen = func(u string) error { got = append(got, u); return nil }
	t.Cleanup(func() { startOpen = prev })

	ls, _ := screen(t, a)
	before := strings.Join(ls[:len(ls)-1], "\n")
	if b := ls[len(ls)-1]; !strings.Contains(b, "example.com/") || !strings.Contains(b, "…") || strings.Contains(b, "https://") {
		t.Errorf("hint line %q", b)
	}
	a.handle(key{r: 'g'})
	ls, _ = screen(t, a)
	if i := rowOf(ls, "PR"); i < 0 || !strings.Contains(ls[i], "1PR") {
		t.Errorf("no digit before the title:\n%s", strings.Join(ls, "\n"))
	}
	if h := plainLines(a.bottomLines(0)); !strings.Contains(h, "1 ↗ PR") {
		t.Errorf("g list %q", h)
	}
	a.handle(key{r: '1'})
	if len(got) != 1 || got[0] != "https://example.com/owner/repo/pull/12345/files/and/more/and/more" {
		t.Fatalf("opened %q", got)
	}
	if pv.cur != "u" || len(pv.back) != 0 || a.msg != "" {
		t.Errorf("cur %q back %v msg %q", pv.cur, pv.back, a.msg)
	}
	ls, _ = screen(t, a)
	if s := strings.Join(ls[:len(ls)-1], "\n"); s != before {
		t.Errorf("the page changed:\n%s\nwas\n%s", s, before)
	}

	startOpen = func(string) error { return errors.New("no open command") }
	a.handle(key{r: 'g'})
	a.handle(key{r: '1'})
	if a.msg != "開けませんでした: no open command" {
		t.Errorf("msg %q", a.msg)
	}

	// A path's Door: no digit, nothing to open.
	a.msg = ""
	pv.cur = "p"
	a.handle(key{r: 'g'})
	if len(a.jumpLinks) != 0 {
		t.Errorf("a path's Link has links %+v", a.jumpLinks)
	}
}

// A jump in a Door's title (a check error; still drawn) stays the row's:
// the URL's OSC 8 and underline cover the rest of the title, not it (a click on it is not the
// URL's, as in the browser). The digit opens what the OSC 8 carries
// (safeURL).
func TestDoorTitleJumpAndSafeURL(t *testing.T) {
	st := testStore(t)
	os.WriteFile(st.ReportPath(), []byte("<Title>題</Title>\n<Section title=\"s\">\n<Item id=\"a\">前</Item>\n<Door id=\"u\" url=\"myapp://x\x01y\">開く [前の行](#a)</Door>\n</Section>\n"), 0o644)
	a := testApp(t, st)
	a.render()
	pv := a.top()
	n := pv.nodeAt("u")
	body := a.linkTitle(pv, n, a.inline(n.Text, cStructure))
	for _, c := range body {
		inRow := strings.ContainsRune("前の行", c.r)
		if inRow != (c.link == "") {
			t.Errorf("%q: link %q", c.r, c.link)
		}
	}
	var got []string
	prev := startOpen
	startOpen = func(u string) error { got = append(got, u); return nil }
	t.Cleanup(func() { startOpen = prev })
	pv.cur = "u"
	a.handle(key{r: 'g'})
	a.handle(key{r: '1'})
	if len(got) != 1 || got[0] != "myapp://xy" {
		t.Errorf("opened %q", got)
	}
}

const inlineSrc = `<Title>題</Title>
<Section title="s">
<Item id="one">ひとつ [PR を見る](https://example.com/owner/repo/pull/12345/files/and/more/and/more)</Item>
<Item id="two">ふたつ [PR](https://example.com/pull/1)
  [アプリ](myapp://some/place) と [パス](docs/x.md)
</Item>
<Door id="l" url="https://example.com/l">題 [外](myapp://x)</Door>
</Section>
`

// A link out in the text is drawn as a Door's URL is (underlined, OSC 8
// to its URL; one with no scheme only colored), and opens the same way:
// g and its digit hand its URL to the OS, nothing moving. With one, the
// hint line leads with its URL; with more, only how many, and the g list
// shows each URL.
func TestInlineLinkOut(t *testing.T) {
	st := testStore(t)
	os.WriteFile(st.ReportPath(), []byte(inlineSrc), 0o644)
	a := testApp(t, st)
	a.render()
	pv := a.top()
	var got []string
	prev := startOpen
	startOpen = func(u string) error { got = append(got, u); return nil }
	t.Cleanup(func() { startOpen = prev })

	const long = "https://example.com/owner/repo/pull/12345/files/and/more/and/more"
	pv.cur = "one"
	ls, _ := screen(t, a)
	before := strings.Join(ls[:len(ls)-1], "\n")
	if b := ls[len(ls)-1]; !strings.HasPrefix(strings.TrimSpace(b), "example.com/") || !strings.Contains(b, "…") {
		t.Errorf("hint line %q", b)
	}
	body := a.inline(pv.nodeAt("one").Text, "")
	for _, c := range body {
		in := strings.ContainsRune("PR を見る", c.r) && c.r != ' ' || c.r == ' ' && c.link != ""
		if in != (c.link == long) || in != strings.Contains(c.st, ul) {
			t.Errorf("%q: link %q st %q", c.r, c.link, c.st)
		}
	}
	if s := body.String(); !strings.Contains(s, "\x1b]8;;"+long+"\x1b\\") {
		t.Errorf("no OSC 8 in %q", s)
	}
	a.handle(key{r: 'g'})
	ls, _ = screen(t, a)
	if i := rowOf(ls, "ひとつ"); i < 0 || !strings.Contains(ls[i], "1PR を見る") {
		t.Errorf("no digit before the link:\n%s", strings.Join(ls, "\n"))
	}
	if h := plainLines(a.bottomLines(0)); !strings.Contains(h, "1 ↗ example.com…ore/and/more") {
		t.Errorf("g list %q", h)
	}
	a.handle(key{r: '1'})
	if len(got) != 1 || got[0] != long {
		t.Fatalf("opened %q", got)
	}
	if pv.cur != "one" || len(pv.back) != 0 || a.msg != "" {
		t.Errorf("cur %q back %v msg %q", pv.cur, pv.back, a.msg)
	}
	ls, _ = screen(t, a)
	if s := strings.Join(ls[:len(ls)-1], "\n"); s != before {
		t.Errorf("the page changed:\n%s\nwas\n%s", s, before)
	}

	// Two (the one in the closed contents too): how many, then each URL
	// in the g list; the path is not a link.
	got = nil
	pv.cur = "two"
	ls, _ = screen(t, a)
	if b := ls[len(ls)-1]; !strings.HasPrefix(strings.TrimSpace(b), "g で 2 つのリンク") || strings.Contains(b, "example.com") {
		t.Errorf("hint line %q", b)
	}
	a.handle(key{r: 'g'})
	if h := plainLines(a.bottomLines(0)); !strings.Contains(h, "1 ↗ example.com/pull/1") || !strings.Contains(h, "2 ↗ myapp://some/place") || strings.Contains(h, "3 ") {
		t.Errorf("g list %q", h)
	}
	a.handle(key{r: '2'})
	if len(got) != 1 || got[0] != "myapp://some/place" {
		t.Fatalf("opened %q", got)
	}

	// In a Door's title, a link out is its own URL's, not the Door's.
	n := pv.nodeAt("l")
	for _, c := range a.linkTitle(pv, n, a.inline(n.Text, cStructure)) {
		want := "https://example.com/l"
		if c.r == '外' {
			want = "myapp://x"
		}
		if c.link != want {
			t.Errorf("%q: link %q, want %q", c.r, c.link, want)
		}
	}
	pv.cur = "l"
	ls, _ = screen(t, a)
	if b := ls[len(ls)-1]; !strings.Contains(b, "example.com/l") {
		t.Errorf("a Door's hint line %q", b)
	}
}

// An Item's title holding an app's link, written [text](myapp://…) or
// bare: each is underlined and an OSC 8 hyperlink to its URL, g puts a
// digit before each, and the digit hands that URL to the OS.
func TestAppLinkInAnItemTitle(t *testing.T) {
	st := testStore(t)
	os.WriteFile(st.ReportPath(), []byte("<Title>題</Title>\n<Section title=\"s\">\n<Item id=\"t\">[アプリで開く](myapp://some/place) か myapp://bare/place.\n  中身\n</Item>\n</Section>\n"), 0o644)
	a := testApp(t, st)
	a.render()
	pv := a.top()
	pv.cur = "t"
	var got []string
	prev := startOpen
	startOpen = func(u string) error { got = append(got, u); return nil }
	t.Cleanup(func() { startOpen = prev })

	_, raw := screen(t, a)
	for _, u := range []string{"myapp://some/place", "myapp://bare/place"} {
		if !strings.Contains(raw, "\x1b]8;;"+u+"\x1b\\") {
			t.Errorf("no OSC 8 to %s", u)
		}
	}
	for _, c := range a.inline(pv.nodeAt("t").Text, "") {
		if c.r == '.' && c.link != "" {
			t.Errorf("the full stop is part of the URL")
		}
	}
	a.handle(key{r: 'g'})
	ls, _ := screen(t, a)
	if i := rowOf(ls, "アプリで開く"); i < 0 || !strings.Contains(ls[i], "1アプリで開く") || !strings.Contains(ls[i], "2myapp://bare/place.") {
		t.Errorf("no digits before the links:\n%s", strings.Join(ls, "\n"))
	}
	a.handle(key{r: '2'})
	a.handle(key{r: 'g'})
	a.handle(key{r: '1'})
	if strings.Join(got, " ") != "myapp://bare/place myapp://some/place" {
		t.Errorf("opened %q", got)
	}
	if pv.cur != "t" || a.msg != "" {
		t.Errorf("cur %q msg %q", pv.cur, a.msg)
	}
}

// Two links to the same URL in a title that wraps, written [text](url)
// and bare: each its own digit, numbered on through the wrap, and both
// open that URL.
func TestSameURLTwiceInAWrappedTitle(t *testing.T) {
	st := testStore(t)
	title := "[アプリで開く](myapp://x) とても長い題がここに続いて、画面の幅では一行に入りきらずに折り返してしまうので、二つ目のリンクは下の段に来る。こちらも同じ所 myapp://x"
	os.WriteFile(st.ReportPath(), []byte("<Title>題</Title>\n<Section title=\"s\">\n<Item id=\"t\">"+title+"\n  中身\n</Item>\n</Section>\n"), 0o644)
	a := testApp(t, st)
	a.t.w = 60
	a.render()
	pv := a.top()
	pv.cur = "t"
	var got []string
	prev := startOpen
	startOpen = func(u string) error { got = append(got, u); return nil }
	t.Cleanup(func() { startOpen = prev })

	ls, _ := screen(t, a)
	if b := ls[len(ls)-1]; !strings.Contains(b, "g で 2 つのリンク") {
		t.Errorf("hint line %q", b)
	}
	a.handle(key{r: 'g'})
	ls, _ = screen(t, a)
	one, two := rowOf(ls, "1アプリで開く"), rowOf(ls, "2myapp://x")
	if one < 0 || two <= one {
		t.Fatalf("digits not 1 then 2 on a lower line (%d, %d):\n%s", one, two, strings.Join(ls, "\n"))
	}
	a.handle(key{r: '1'})
	a.handle(key{r: 'g'})
	a.handle(key{r: '2'})
	if strings.Join(got, " ") != "myapp://x myapp://x" {
		t.Errorf("opened %q", got)
	}
}

const sameLinesSrc = "<Title>題</Title>\n<Section title=\"s\">\n<Item id=\"t\">確認 myapp://y\n  - 確認 myapp://y\n  - 確認 myapp://y\n  - **頭**: a myapp://z\n  - a myapp://z\n</Item>\n</Section>\n"

// Lines of one row with the same text (two content lines alike, one like
// the title, one like a head word's body) each draw their own digits:
// 1 to 5, each once.
func TestSameTextLinesDrawTheirOwnDigits(t *testing.T) {
	st := testStore(t)
	os.WriteFile(st.ReportPath(), []byte(sameLinesSrc), 0o644)
	a := testApp(t, st)
	a.render()
	pv := a.top()
	pv.cur = "t"
	pv.open["t"] = true
	a.handle(key{r: 'g'})
	ls, _ := screen(t, a)
	body := strings.Join(ls[:len(ls)-2], "\n")
	want := []string{"確認 1myapp://y", "確認 2myapp://y", "確認 3myapp://y", "4myapp://z", "a 5myapp://z"}
	at := -1
	for _, w := range want {
		i := strings.Index(body, w)
		if i <= at || strings.Count(body, w) != 1 {
			t.Fatalf("%q not once, after the one before:\n%s", w, body)
		}
		at = i
	}
}

const contentLineSrc = "<Title>題</Title>\n<Section title=\"s\">\n<Item id=\"t\" state=\"doing\" look=\"y\">作業 [PR](https://example.com/pr)\n  - 一つ目\n    - 飛ぶ: myapp://tab/x\n</Item>\n</Section>\n"

// With the cursor on a line of an open Item's contents, g numbers the
// Item's links as with the cursor on its title (1 the title's, 2 the
// nested line's), the hint line leads with that line's URL, and its digit
// hands the URL to the OS.
func TestGOnAContentLine(t *testing.T) {
	st := testStore(t)
	os.WriteFile(st.ReportPath(), []byte(contentLineSrc), 0o644)
	a := testApp(t, st)
	a.render()
	pv := a.top()
	pv.open["t"] = true
	var line *report.Node
	report.WalkDeep(a.b.Report.Nodes, func(n *report.Node) {
		if n.Text == "飛ぶ: myapp://tab/x" {
			line = n
		}
	})
	if line == nil || !line.Inner {
		t.Fatalf("no content line: %+v", line)
	}
	var got []string
	prev := startOpen
	startOpen = func(u string) error { got = append(got, u); return nil }
	t.Cleanup(func() { startOpen = prev })

	digits := func() []string {
		ls, _ := screen(t, a)
		// without the cursor's >
		return []string{strings.Replace(ls[rowOf(ls, "作業")], ">", " ", 1), strings.Replace(ls[rowOf(ls, "飛ぶ")], ">", " ", 1)}
	}
	pv.cur = "t"
	a.handle(key{r: 'g'})
	onTitle := digits()
	a.handle(key{name: "esc"})
	pv.cur = line.Key
	ls, _ := screen(t, a)
	if b := ls[len(ls)-1]; !strings.HasPrefix(strings.TrimSpace(b), "myapp://tab/x") {
		t.Errorf("hint line %q", b)
	}
	a.handle(key{r: 'g'})
	onLine := digits()
	if !strings.Contains(onLine[0], "1PR") || !strings.Contains(onLine[1], "2myapp://tab/x") {
		t.Fatalf("no digits with the cursor on the content line: %q", onLine)
	}
	if strings.Join(onLine, "\n") != strings.Join(onTitle, "\n") {
		t.Errorf("digits differ: on the line %q, on the title %q", onLine, onTitle)
	}
	a.handle(key{r: '2'})
	if strings.Join(got, " ") != "myapp://tab/x" || pv.cur != line.Key {
		t.Errorf("opened %q, cur %q", got, pv.cur)
	}
}

// With the cursor on a line nested under a "- " row in a Section, g
// numbers that line's links only (its link 1, its jump 2: the row above
// is a row of its own, SPEC.md 数字の単位), and 1 opens that line's URL,
// the one the hint line shows. On the "- " row, only its own.
func TestGOnANestedListLine(t *testing.T) {
	st := testStore(t)
	os.WriteFile(st.ReportPath(), []byte("<Title>題</Title>\n<Section title=\"s\">\n<Item id=\"a\">前</Item>\n- 親 https://example.com/p\n  - 下 https://example.com/p/q [j](#a)\n</Section>\n"), 0o644)
	a := testApp(t, st)
	a.render()
	pv := a.top()
	var sub *report.Node
	report.WalkDeep(a.b.Report.Nodes, func(n *report.Node) {
		if n.Text == "下 https://example.com/p/q [j](#a)" {
			sub = n
		}
	})
	if sub == nil {
		t.Fatal("no nested line")
	}
	var got []string
	prev := startOpen
	startOpen = func(u string) error { got = append(got, u); return nil }
	t.Cleanup(func() { startOpen = prev })
	pv.cur = sub.Key
	ls, _ := screen(t, a)
	if b := ls[len(ls)-1]; !strings.Contains(b, "example.com/p/q") {
		t.Errorf("hint line %q", b)
	}
	a.handle(key{r: 'g'})
	ls, _ = screen(t, a)
	if p, q := ls[rowOf(ls, "親")], ls[rowOf(ls, "下")]; !strings.Contains(p, " https://example.com/p") || !strings.Contains(q, "1https://example.com/p/q") || !strings.Contains(q, "2j") {
		t.Fatalf("digits:\n%s", strings.Join(ls, "\n"))
	}
	a.handle(key{r: '1'})
	if strings.Join(got, " ") != "https://example.com/p/q" {
		t.Errorf("opened %q", got)
	}
	pv.cur = sub.Up.Key
	a.handle(key{r: 'g'})
	ls, _ = screen(t, a)
	if p, q := ls[rowOf(ls, "親")], ls[rowOf(ls, "下")]; !strings.Contains(p, "1https://example.com/p") || !strings.Contains(q, " https://example.com/p/q") || !strings.Contains(q, " j") {
		t.Fatalf("digits on the row:\n%s", strings.Join(ls, "\n"))
	}
}
