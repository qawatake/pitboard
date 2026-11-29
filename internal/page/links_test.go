package page

import (
	"slices"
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

// LinksOf: in order, one per target, not to itself; Follow opens every
// Fold around the target; Thing spans carry Target and the digit.
func TestRowLinks(t *testing.T) {
	b := open(t, linksSrc)
	a := find(b.Page(false).Things, "a")
	if len(a.Links) != 3 || a.Links[0] != (Link{Text: "作業", Target: "work", Num: 1}) || a.Links[1].Target != "other" || a.Links[2].Num != 3 {
		t.Fatalf("links %+v", a.Links)
	}
	var tgt Span
	for _, s := range a.Title {
		if s.Target == "work" {
			tgt = s
			break
		}
	}
	if tgt.Num != 1 || tgt.URL != "" || tgt.Style != StyleLink {
		t.Errorf("title span %+v", tgt)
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
// (a row link, a path, javascript:) not at all.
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

// A Link's URL is its first link (the title itself), told by ↗; a path's
// Link has none, and a URL that does not open has none either.
func TestLinkURLIsALink(t *testing.T) {
	b := open(t, `<Title>題</Title>
<Section title="s">
  <Item id="other">もう一つ</Item>
  <Link id="u" url="myapp://some/place">アプリ [別](#other)</Link>
  <Link id="p" path="docs/x.md">パス</Link>
  <Link id="j" url="javascript:alert(1)">js</Link>
</Section>
`)
	u := report.ByID(b.Report.Nodes, "u")
	ls := b.LinksOf(u)
	if len(ls) != 2 || ls[0].URL != "myapp://some/place" || ls[0].Opens != OpensApp || ls[0].Num != 1 || ls[1].Target != "other" || ls[1].Num != 2 {
		t.Fatalf("links %+v", ls)
	}
	if b.URLNum(u) != 1 || b.LinkNums(u)["other"] != 2 || b.LinkNums(u)["myapp://some/place"] != 1 || len(b.LinkNums(u)) != 2 {
		t.Errorf("nums %d %v", b.URLNum(u), b.LinkNums(u))
	}
	if w := b.LinkHintWord(ls[0], LinkHintMax); w != "↗ アプリ 別" {
		t.Errorf("hint %q", w)
	}
	for _, id := range []string{"p", "j"} {
		if ls := b.LinksOf(report.ByID(b.Report.Nodes, id)); len(ls) != 0 {
			t.Errorf("%s: links %+v", id, ls)
		}
	}
	m := open(t, "<Title>題</Title>\n<Link id=\"m\" url=\"https://example.com/\">PR</Link>\n")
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
// appear (title, then contents) among the row links, one per URL; one
// with no scheme or a refused one is not. With one, the line goes where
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
  <Link id="l" url="https://example.com/l">題 [外](myapp://x)</Link>
  <Link id="p" path="docs/x.md">パス</Link>
</Section>
`)
	a := report.ByID(b.Report.Nodes, "a")
	ls := b.LinksOf(a)
	type got struct {
		URL, Target string
		InText      bool
		Num         int
	}
	var g []got
	for _, l := range ls {
		g = append(g, got{l.URL, l.Target, l.InText, l.Num})
	}
	want := []got{{"https://example.com/pull/1", "", true, 1}, {"", "other", false, 2}, {"myapp://some/place", "", true, 3}}
	if !slices.Equal(g, want) {
		t.Fatalf("links %+v, want %+v", g, want)
	}
	if ls[0].Opens != OpensTab || ls[2].Opens != OpensApp || ls[0].Text != "PR" {
		t.Errorf("links %+v", ls)
	}
	if n := b.LinkNums(a); n["https://example.com/pull/1"] != 1 || n["myapp://some/place"] != 3 || b.URLNum(a) != 0 {
		t.Errorf("nums %v %d", n, b.URLNum(a))
	}
	if d := b.DestOf(a); d == nil || d.Word != "g で 2 つのリンク" || d.URL != "" {
		t.Errorf("dest %+v", d)
	}
	if d := b.DestOf(report.ByID(b.Report.Nodes, "one")); d == nil || *d != (Dest{URL: "https://example.com/pull/1", Opens: OpensTab}) {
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
	if d := b.DestOf(report.ByID(b.Report.Nodes, "other")); d != nil {
		t.Errorf("other: dest %+v", d)
	}
	// A Link goes where its own url / path does, whatever its title holds.
	l := report.ByID(b.Report.Nodes, "l")
	if d := b.DestOf(l); d == nil || *d != (Dest{URL: "https://example.com/l", Opens: OpensTab}) {
		t.Errorf("l: dest %+v", d)
	}
	if ls := b.LinksOf(l); len(ls) != 2 || ls[0].InText || !ls[1].InText || b.URLNum(l) != 1 {
		t.Errorf("l: links %+v", ls)
	}
	if d := b.DestOf(report.ByID(b.Report.Nodes, "p")); d == nil || *d != (Dest{Path: "docs/x.md"}) {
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
	if !slices.Equal(nums, []int{1, 2, 3, 1, 0}) {
		t.Errorf("span digits %v", nums)
	}
}
