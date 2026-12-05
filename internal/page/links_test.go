package page

import (
	"slices"
	"strings"
	"testing"

	"github.com/qawatake/pitboard/internal/report"
)

const linksSrc = `<Title>題</Title>
<Section title="s">
  <Item id="a">見て [作業](#work) と [作業 again](#work) と [自分](#a)
    中身の [もう一つ](#other)
    - 箇条の [三つ目](#n1)
  </Item>
  <Item id="other">もう一つ</Item>
</Section>
<Notice id="n1">お知らせ</Notice>
<Fold title="外">
  <Fold title="中">
    <Item id="work">作業の行</Item>
  </Fold>
</Fold>
`

// LinksOf: in order, each counted as seen (two to one row are two), not
// to itself; Follow opens every Fold around the target; Thing spans carry
// Target and the digit.
func TestJumps(t *testing.T) {
	b := open(t, linksSrc)
	a := find(b.Page(false).Things, "a")
	if len(a.Links) != 4 || a.Links[0] != (Link{Text: "作業", Target: "work", Num: 1}) || a.Links[1] != (Link{Text: "作業 again", Target: "work", Num: 2}) || a.Links[2].Target != "other" || a.Links[3].Num != 4 {
		t.Fatalf("links %+v", a.Links)
	}
	var nums []int
	for _, s := range a.Title {
		if s.Target == "work" {
			if s.URL != "" || s.Style != StyleLink {
				t.Errorf("title span %+v", s)
			}
			nums = append(nums, s.Num)
		}
	}
	if !slices.Equal(nums, []int{1, 2}) {
		t.Errorf("title span digits %v", nums)
	}
	f, ok := b.Follow("work")
	if !ok || f.Key == "" || len(f.Open) != 2 || f.Hidden {
		t.Errorf("follow %+v %v", f, ok)
	}
	if _, ok := b.Follow("nope"); ok {
		t.Error("followed a row that is not there")
	}
	// A target gone from the report (written since check ran) is plain.
	b2 := open(t, "<Item id=\"x\">[gone](#zz)</Item>\n")
	x := find(b2.Page(false).Things, "x")
	if len(x.Links) != 0 || x.Title[0].Style != StylePlain {
		t.Errorf("unknown target %+v %+v", x.Links, x.Title)
	}
}

// How a link opens is decided here, for every screen (report.Opens):
// http(s) in a new tab, an app's own scheme handed to the OS, the rest
// (a jump, a path, javascript:) not at all.
func TestOpensOf(t *testing.T) {
	for url, want := range map[string]Opens{
		"https://e": OpensTab, "HTTP://e": OpensTab, "myapp://some/place": OpensApp,
		"javascript:x": "", "file:///x": "", "docs/x.md": "", "#a": "",
	} {
		if got := OpensOf(url); got != want {
			t.Errorf("OpensOf(%q) = %q, want %q", url, got, want)
		}
	}
	ss := Spans("a [w](https://e) [t](myapp://x) [j](javascript:x) [r](#r)")
	var got []Opens
	for _, s := range ss {
		if s.Style == StyleLink {
			got = append(got, s.Opens)
		}
	}
	if want := []Opens{OpensTab, OpensApp, "", ""}; !slices.Equal(got, want) {
		t.Errorf("span opens %q, want %q", got, want)
	}
}

// A Door's URL is its first link (the title itself), told by ↗; a path's
// Door has none, and a URL that does not open has none either. (A jump
// in a Door's title is a check error; the screens still number it.)
func TestDoorURLIsALink(t *testing.T) {
	b := open(t, `<Title>題</Title>
<Section title="s">
  <Item id="other">もう一つ</Item>
  <Door id="u" url="myapp://some/place">アプリ [別](#other)</Door>
  <Door id="p" path="docs/x.md">パス</Door>
  <Door id="j" url="javascript:alert(1)">js</Door>
</Section>
`)
	u := report.ByID(b.Report.Nodes, "u")
	ls := b.LinksOf(u, false)
	if len(ls) != 2 || ls[0].URL != "myapp://some/place" || ls[0].Opens != OpensApp || ls[0].Num != 1 || ls[1].Target != "other" || ls[1].Num != 2 {
		t.Fatalf("links %+v", ls)
	}
	if b.URLNum(u) != 1 || !slices.Equal(b.LinkNums(u, false)[u], []int{2}) || len(b.LinkNums(u, false)) != 1 {
		t.Errorf("nums %d %v", b.URLNum(u), b.LinkNums(u, false))
	}
	if w := b.LinkHintWord(ls[0], LinkHintMax); w != "↗ アプリ 別" {
		t.Errorf("hint %q", w)
	}
	for _, id := range []string{"p", "j"} {
		if ls := b.LinksOf(report.ByID(b.Report.Nodes, id), false); len(ls) != 0 {
			t.Errorf("%s: links %+v", id, ls)
		}
	}
	m := open(t, "<Title>題</Title>\n<Door id=\"m\" url=\"https://example.com/\">PR</Door>\n")
	n := report.ByID(m.Report.Nodes, "m")
	var hint string
	for _, h := range m.Offer(n, Touch{}).Hints {
		if h.Do == "link" {
			hint = h.Key + " " + h.Word
		}
	}
	if hint != "g 1 ↗ PR" {
		t.Errorf("offer hint %q", hint)
	}
}

// A link out in the text is one of the line's links, in the order they
// appear (title, then contents) among the jumps, each counted as seen
// (the same URL twice is two links); one with no scheme or a refused one
// is not. With one, the line goes where
// it does (Dest); with more, only how many.
func TestInlineLinksOut(t *testing.T) {
	b := open(t, `<Title>題</Title>
<Section title="s">
  <Item id="other">もう一つ</Item>
  <Item id="a">題の [PR](https://example.com/pull/1) と [別](#other)
    [アプリ](myapp://some/place) と [同じ PR](https://example.com/pull/1)、[パス](docs/x.md)、`+"`[c](https://e/c)`"+`
  </Item>
  <Item id="one">ひとつ
    [PR](https://example.com/pull/1)
  </Item>
  <Door id="l" url="https://example.com/l">題 [外](myapp://x)</Door>
  <Door id="p" path="docs/x.md">パス</Door>
</Section>
`)
	a := report.ByID(b.Report.Nodes, "a")
	ls := b.LinksOf(a, false)
	type got struct {
		URL, Target string
		InText      bool
		Num         int
	}
	var g []got
	for _, l := range ls {
		g = append(g, got{l.URL, l.Target, l.InText, l.Num})
	}
	want := []got{{"https://example.com/pull/1", "", true, 1}, {"", "other", false, 2}, {"myapp://some/place", "", true, 3}, {"https://example.com/pull/1", "", true, 4}}
	if !slices.Equal(g, want) {
		t.Fatalf("links %+v, want %+v", g, want)
	}
	if ls[0].Opens != OpensTab || ls[2].Opens != OpensApp || ls[0].Text != "PR" {
		t.Errorf("links %+v", ls)
	}
	if n := b.LinkNums(a, false); !slices.Equal(n[a], []int{1, 2}) || !slices.Equal(n[a.Body[0]], []int{3, 4, 0}) || b.URLNum(a) != 0 {
		t.Errorf("nums %v %d", n, b.URLNum(a))
	}
	if d := b.DestOf(a, false); d == nil || d.Word != "g で 3 つのリンク" || d.URL != "" {
		t.Errorf("dest %+v", d)
	}
	if d := b.DestOf(report.ByID(b.Report.Nodes, "one"), false); d == nil || *d != (Dest{URL: "https://example.com/pull/1", Opens: OpensTab}) {
		t.Errorf("one: dest %+v", d)
	}
	var hint string
	for _, h := range b.Offer(report.ByID(b.Report.Nodes, "one"), Touch{}).Hints {
		if h.Do == "link" {
			hint = h.Key + " " + h.Word
		}
	}
	if hint != "g 1 ↗ PR" {
		t.Errorf("one: offer hint %q", hint)
	}
	if d := b.DestOf(report.ByID(b.Report.Nodes, "other"), false); d != nil {
		t.Errorf("other: dest %+v", d)
	}
	// A Door goes where its own url / path does, whatever its title holds.
	l := report.ByID(b.Report.Nodes, "l")
	if d := b.DestOf(l, false); d == nil || *d != (Dest{URL: "https://example.com/l", Opens: OpensTab}) {
		t.Errorf("l: dest %+v", d)
	}
	if ls := b.LinksOf(l, false); len(ls) != 2 || ls[0].InText || !ls[1].InText || b.URLNum(l) != 1 {
		t.Errorf("l: links %+v", ls)
	}
	if d := b.DestOf(report.ByID(b.Report.Nodes, "p"), false); d == nil || *d != (Dest{Path: "docs/x.md"}) {
		t.Errorf("p: dest %+v", d)
	}
	// The spans get their digits by URL.
	p := b.Page(false)
	var nums []int
	var walk func(ts []*Thing)
	walk = func(ts []*Thing) {
		for _, t := range ts {
			if t.Key == a.Key {
				for _, s := range t.Title {
					if s.Style == StyleLink {
						nums = append(nums, s.Num)
					}
				}
				for _, c := range t.Body {
					for _, s := range c.Title {
						if s.Style == StyleLink {
							nums = append(nums, s.Num)
						}
					}
				}
			}
			walk(t.Kids)
		}
	}
	walk(p.Things)
	if !slices.Equal(nums, []int{1, 2, 3, 4, 0}) {
		t.Errorf("span digits %v", nums)
	}
}

// The same URL twice in a title, as [text](url) and bare: two links, two
// digits on the spans the browser draws (1 and 2), one URL.
func TestSameURLTwiceIsTwoLinks(t *testing.T) {
	b := open(t, "<Title>題</Title>\n<Section title=\"s\">\n<Item id=\"t\">[アプリで開く](myapp://x) と、同じ所 myapp://x\n  **頭**: [中](myapp://x)\n</Item>\n</Section>\n")
	it := find(b.Page(false).Things, "t")
	if len(it.Links) != 3 || it.Links[0].URL != "myapp://x" || it.Links[1].URL != "myapp://x" || it.Links[1].Num != 2 || it.Links[2].Num != 3 {
		t.Fatalf("links %+v", it.Links)
	}
	var nums []int
	for _, s := range it.Title {
		if s.Style == StyleLink {
			nums = append(nums, s.Num)
		}
	}
	for _, c := range it.Body {
		for _, s := range c.Title {
			if s.Style == StyleLink {
				nums = append(nums, s.Num)
			}
		}
	}
	if !slices.Equal(nums, []int{1, 2, 3}) {
		t.Errorf("span digits %v", nums)
	}
	if d := b.DestOf(report.ByID(b.Report.Nodes, "t"), false); d == nil || d.Word != "g で 3 つのリンク" {
		t.Errorf("dest %+v", d)
	}
}

// Lines of one row with the same text (two content lines alike, one like
// the title, one like a head word's body): the spans the browser draws
// carry 1 to 5, each once.
func TestSameTextLinesGetTheirOwnDigits(t *testing.T) {
	b := open(t, "<Title>題</Title>\n<Section title=\"s\">\n<Item id=\"t\">確認 myapp://y\n  - 確認 myapp://y\n  - 確認 myapp://y\n  - **頭**: a myapp://z\n  - a myapp://z\n</Item>\n</Section>\n")
	it := find(b.Page(false).Things, "t")
	var nums []int
	var walk func(ts []*Thing)
	collect := func(ss []Span) {
		for _, s := range ss {
			if s.Style == StyleLink {
				nums = append(nums, s.Num)
			}
		}
	}
	walk = func(ts []*Thing) {
		for _, c := range ts {
			collect(c.Title)
			walk(c.Subs)
		}
	}
	collect(it.Title)
	walk(it.Body)
	if !slices.Equal(nums, []int{1, 2, 3, 4, 5}) {
		t.Errorf("span digits %v", nums)
	}
}

// A line of a row's contents has the row's links (the same digits as on
// the title, for the browser's g list and digit), its spans its own
// digits, and goes where its own link out does.
func TestContentLineHasItsRowsLinks(t *testing.T) {
	b := open(t, "<Title>題</Title>\n<Section title=\"s\">\n<Item id=\"t\" state=\"doing\" look=\"y\">作業 [PR](https://example.com/pr)\n  - 一つ目\n    - 飛ぶ: myapp://tab/x\n</Item>\n</Section>\n")
	it := find(b.Page(false).Things, "t")
	var line *Thing
	var walk func(ts []*Thing)
	walk = func(ts []*Thing) {
		for _, c := range ts {
			if c.Node != nil && c.Node.Text == "飛ぶ: myapp://tab/x" {
				line = c
			}
			walk(c.Subs)
		}
	}
	walk(it.Body)
	if line == nil {
		t.Fatal("no content line")
	}
	if !slices.Equal(line.Links, it.Links) || len(line.Links) != 2 || line.Links[1].URL != "myapp://tab/x" || line.Links[1].Num != 2 {
		t.Errorf("links %+v, the row's %+v", line.Links, it.Links)
	}
	var nums []int
	for _, s := range line.Title {
		if s.Style == StyleLink {
			nums = append(nums, s.Num)
		}
	}
	if !slices.Equal(nums, []int{2}) {
		t.Errorf("span digits %v", nums)
	}
	if line.Row != "t" || it.Row != "" {
		t.Errorf("row: the line's %q, the Item's %q", line.Row, it.Row)
	}
	if line.Dest == nil || *line.Dest != (Dest{URL: "myapp://tab/x", Opens: OpensApp}) {
		t.Errorf("dest %+v", line.Dest)
	}
	if it.Dest == nil || it.Dest.Word != "g で 2 つのリンク" {
		t.Errorf("the row's dest %+v", it.Dest)
	}
	if d := b.DestOf(report.ByID(b.Report.Nodes, "t").Body[0], false); d != nil {
		t.Errorf("a content line with no link: dest %+v", d)
	}
}

// The nested lines of a "- " row in a Section are rows of their own
// (SPEC.md 数字の単位): the row numbers its own text only, and each line
// under it its own, wherever the cursor is.
func TestNestedListLinesAreRowsOfTheirOwn(t *testing.T) {
	b := open(t, "<Title>題</Title>\n<Section title=\"s\">\n<Item id=\"a\">前</Item>\n- 親 https://example.com/p\n  - 下 https://example.com/p/q [j](#a)\n1. 番号 https://example.com/n\n   - 番号の下 https://example.com/n/q\n</Section>\n")
	nodes := map[string]*report.Node{}
	report.WalkDeep(b.Report.Nodes, func(n *report.Node) { nodes[strings.Fields(n.Text + " -")[0]] = n })
	for _, x := range []struct {
		line string
		urls []string
	}{
		{"親", []string{"https://example.com/p"}},
		{"下", []string{"https://example.com/p/q", "#a"}},
		{"番号", []string{"https://example.com/n"}},
		{"番号の下", []string{"https://example.com/n/q"}},
	} {
		n := nodes[x.line]
		if n == nil || LinkRow(n) != n || OwnLine(n) {
			t.Fatalf("%s: %v", x.line, n)
		}
		var got []string
		for i, l := range b.LinksOf(n, false) {
			if l.Num != i+1 {
				t.Errorf("%s: %+v", x.line, l)
			}
			got = append(got, l.URL+map[bool]string{true: "#" + l.Target}[l.Target != ""])
		}
		if !slices.Equal(got, x.urls) {
			t.Errorf("%s: links %q", x.line, got)
		}
	}
	// The spans the browser draws: each line its own 1 (and 2).
	var nums []int
	var walk func(ts []*Thing)
	walk = func(ts []*Thing) {
		for _, t := range ts {
			for _, s := range t.Title {
				if s.Style == StyleLink {
					nums = append(nums, s.Num)
				}
			}
			walk(t.Kids)
			walk(t.Subs)
		}
	}
	walk(b.Page(false).Things)
	if !slices.Equal(nums, []int{1, 1, 2, 1, 1}) {
		t.Errorf("span digits %v", nums)
	}
}

// An Ask's options are its text (SPEC.md 数字の単位): their links follow
// the question's, and the browser's spans carry those digits.
func TestOptionLinksAreTheAsks(t *testing.T) {
	b := open(t, "<Title>題</Title>\n<Section title=\"s\">\n<Ask id=\"q\">問い [A](https://e.com/a)\n  <Option key=\"a\">はい [B](https://e.com/b)</Option>\n  <Option key=\"b\">いいえ</Option>\n</Ask>\n</Section>\n")
	q := report.ByID(b.Report.Nodes, "q")
	ls := b.LinksOf(q, false)
	if len(ls) != 2 || ls[1].URL != "https://e.com/b" || ls[1].Num != 2 {
		t.Fatalf("links %+v", ls)
	}
	if LinkRow(q.Kids[0]) != q {
		t.Errorf("the option's row %v", LinkRow(q.Kids[0]))
	}
	ask := find(b.Page(false).Things, "q")
	o := ask.Kids[0]
	var nums []int
	for _, s := range o.Title {
		if s.Style == StyleLink {
			nums = append(nums, s.Num)
		}
	}
	if !slices.Equal(nums, []int{2}) || o.Row != "q" {
		t.Errorf("option: digits %v, row %q", nums, o.Row)
	}
}
