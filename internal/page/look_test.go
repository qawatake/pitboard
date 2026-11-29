package page

import (
	"strings"
	"testing"
)

const lookSrc = `<Title>題</Title>

<Section title="あなたへ">
  <Item id="a" look="y">> CLI はいつ？
    次に作る。
    <Look>
      hook が先なので、1 つ後ろにした。
      - 理由 1
      - 理由 2
    </Look>
    変わらない行。
  </Item>
  <Look>節の直下の段落。</Look>
</Section>

<Fold title="済んだこと">
  <Item id="b">中の項目
    <Look>中の Look。</Look>
  </Item>
</Fold>
`

// thingKeys is the keys of the lines of p in the order of the page.
func lookLines(p *Page) map[string]*Thing {
	out := map[string]*Thing{}
	var walk func(ts []*Thing)
	walk = func(ts []*Thing) {
		for _, t := range ts {
			for _, s := range t.Title {
				out[s.Text] = t
			}
			walk(t.Kids)
			walk(t.Body)
			walk(t.Subs)
		}
	}
	walk(p.Things)
	return out
}

// The lines the AI wrapped in <Look> are unread as one: the first with
// a ●, the rest with a bar; the Item and the Fold they are in get the ●
// too, but the counts and space count each Look once.
func TestLookMarks(t *testing.T) {
	b := open(t, lookSrc)
	b.MarkViewed(b.node("a")) // the answer was read before the Look came
	p := b.Page(false)
	ls := lookLines(p)
	first, r1, r2, other := ls["hook が先なので、1 つ後ろにした。"], ls["理由 1"], ls["理由 2"], ls["変わらない行。"]
	if first.Mark != MarkNew || first.Bar || r1.Mark != MarkNew || !r1.Bar || !r2.Bar || other.Mark != MarkNone || other.Bar {
		t.Errorf("marks: first %v/%v r1 %v/%v r2 %v other %v", first.Mark, first.Bar, r1.Mark, r1.Bar, r2.Bar, other.Mark)
	}
	if !first.Actions.Read || other.Actions.Read {
		t.Error("r is offered where it does not act")
	}
	if a := find(p.Things, "a"); a.Mark != MarkNew || a.Bar {
		t.Errorf("the Item's row: %v", a.Mark)
	}
	if f := p.Things[2]; f.Mark != MarkNew {
		t.Errorf("the Fold: %v", f.Mark)
	}
	if p.Unread != 3 {
		t.Errorf("unread %d, want 3 (one per Look)", p.Unread)
	}
	var next []string
	for _, n := range p.Next {
		next = append(next, n.Key+" "+strings.Join(n.Folds, ","))
	}
	if len(next) != 3 || next[0] != first.Key+" a" || next[1] != ls["節の直下の段落。"].Key+" " || !strings.HasSuffix(next[2], " fold:1,b") {
		t.Errorf("next %q", next)
	}

	// r on a line of the Look reads it all; the Item's row mark goes with it.
	if msg, _ := b.Read(r2.Key, "r"); msg == "" {
		t.Fatal("r did nothing")
	}
	p = b.Page(false)
	ls = lookLines(p)
	if ls["hook が先なので、1 つ後ろにした。"].Mark != MarkNone || ls["理由 1"].Bar || find(p.Things, "a").Mark != MarkNone || p.Unread != 2 {
		t.Errorf("after r: unread %d", p.Unread)
	}
	// u takes it back.
	if _, err := b.Undo(); err != nil {
		t.Fatal(err)
	}
	if p = b.Page(false); p.Unread != 3 {
		t.Errorf("after u: unread %d", p.Unread)
	}
	// r on the Item reads it and its Looks; on the Fold, all it holds.
	b.Read("a", "r")
	b.Read("fold:1", "r")
	if p = b.Page(false); p.Unread != 1 || find(p.Things, "a").Mark != MarkNone || p.Things[2].Mark != MarkNone {
		t.Errorf("after r on the Item and the Fold: unread %d", p.Unread)
	}
	// Rewritten inside, the Look is unread again; the Item's own mark is
	// not (its contents are not in its key).
	write(t, b.Store, strings.Replace(lookSrc, "理由 2", "理由 2 (直した)", 1))
	b.Report.Load()
	p = b.Page(false)
	if p.Unread != 2 || find(p.Things, "a").Mark != MarkNew || lookLines(p)["次に作る。"].Mark != MarkNone {
		t.Errorf("rewritten: unread %d", p.Unread)
	}
	write(t, b.Store, strings.Replace(lookSrc, "変わらない行。", "書き換えた行。", 1))
	b.Report.Load()
	if p = b.Page(false); find(p.Things, "a").Mark != MarkNone {
		t.Error("a line outside the Look marked the Item")
	}
	// A comment on a line of the Look reads it.
	write(t, b.Store, strings.Replace(lookSrc, "理由 1", "理由 1 (直した)", 1))
	b.Report.Load()
	p = b.Page(false)
	l := lookLines(p)["理由 2"]
	if l.Mark != MarkNone {
		b.Comment(l.Target, "理由 2", "これは？")
	} else {
		t.Fatal("the Look is not unread")
	}
	if p = b.Page(false); find(p.Things, "a").Mark != MarkNone {
		t.Error("a comment on the Look did not read it")
	}
	// A comes to all of them.
	write(t, b.Store, strings.Replace(lookSrc, "中の Look。", "中の Look (直した)。", 1))
	b.Report.Load()
	b.ReadAll("A")
	if p = b.Page(false); p.Unread != 0 {
		t.Errorf("after A: unread %d", p.Unread)
	}
}
