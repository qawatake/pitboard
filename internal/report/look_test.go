package report

import (
	"fmt"
	"strings"
	"testing"
)

const lookReport = `<Section title="s">
  <Item id="a" look="y">> When does the CLI come?
    Next, after the viewer.
    <Look>It needs the hook first,
    so it moved one step back.</Look>
    - one
    <Look>
      - two
        - two and a half
    </Look>
    - three
  </Item>
  <Look>A paragraph in the section.</Look>
</Section>
`

func TestLookParse(t *testing.T) {
	nodes, probs, _ := Parse(lookReport)
	if len(probs) != 0 {
		t.Fatal(probs)
	}
	a := ByID(nodes, "a")
	var got []string
	for _, b := range a.Body {
		got = append(got, b.Text)
	}
	// The tag ends a paragraph but not a list: two..three are one list
	// with one, two's nested line under it.
	if want := []string{"Next, after the viewer.", "It needs the hook first, so it moved one step back.", "one", "two", "three"}; strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("body: %q", got)
	}
	for _, b := range a.Body[2:] {
		if b.Level != 0 || b.Gap {
			t.Errorf("%q: level %d gap %v", b.Text, b.Level, b.Gap)
		}
	}
	if len(a.Body[3].Subs) != 1 || a.Body[3].Subs[0].Level != 1 {
		t.Fatalf("two's nested line: %+v", a.Body[3].Subs)
	}
	ls := Looks(nodes)
	if len(ls) != 3 {
		t.Fatalf("%d looks", len(ls))
	}
	if ls[0].Row != a || len(ls[0].Lines) != 1 || ls[0].Lines[0] != a.Body[1] || a.Body[1].Wrap != ls[0] {
		t.Errorf("first look: %+v", ls[0])
	}
	if len(ls[1].Lines) != 2 || ls[1].Lines[0] != a.Body[3] || ls[1].Lines[1] != a.Body[3].Subs[0] {
		t.Errorf("second look: %+v", ls[1].Lines)
	}
	if a.Body[0].Wrap != nil || a.Body[2].Wrap != nil || a.Body[4].Wrap != nil {
		t.Error("lines outside a Look are marked")
	}
	if ls[2].Row != nil || !strings.HasPrefix(ls[2].Key, "Look|\n") {
		t.Errorf("a Look in a section: row %v key %q", ls[2].Row, ls[2].Key)
	}
	if !strings.HasPrefix(ls[0].Key, "Look|a\n") {
		t.Errorf("key %q", ls[0].Key)
	}
	if got := LooksIn(a); len(got) != 2 || got[0] != ls[0] || got[1] != ls[1] {
		t.Errorf("LooksIn: %v", got)
	}
}

func TestLookKeys(t *testing.T) {
	key := func(src string) []string {
		nodes, probs, _ := Parse(src)
		if len(probs) != 0 {
			t.Fatal(src, probs)
		}
		var out []string
		for _, l := range Looks(nodes) {
			out = append(out, l.Key)
		}
		return out
	}
	one := key("<Item id=\"a\">t\n<Look>x</Look>\n</Item>")
	// Indented under the tag or not, the same.
	if two := key("<Item id=\"a\">t\n  <Look>\n    x\n  </Look>\n</Item>"); two[0] != one[0] {
		t.Errorf("%q != %q", two, one)
	}
	if other := key("<Item id=\"a\">t\n<Look>y</Look>\n</Item>"); other[0] == one[0] {
		t.Error("the key does not change with the text")
	}
	if other := key("<Item id=\"b\">t\n<Look>x</Look>\n</Item>"); other[0] == one[0] {
		t.Error("the key does not change with the row")
	}
	// The title, the state and other lines are not in it.
	if other := key("<Item id=\"a\" state=\"done\">u\nmore\n<Look>x</Look>\n</Item>"); other[0] != one[0] {
		t.Errorf("%q != %q", other, one)
	}
	if twice := key("<Item id=\"a\">t\n<Look>x</Look>\nmid\n<Look>x</Look>\n</Item>"); twice[0] == twice[1] || !strings.HasPrefix(twice[1], "Look#2|") {
		t.Errorf("same Look twice: %q", twice)
	}
	code := key("<Item id=\"a\">t\n<Look>\n<Code>\nx := 1\n</Code>\n</Look>\n</Item>")
	if code2 := key("<Item id=\"a\">t\n<Look>\n<Code>\nx := 2\n</Code>\n</Look>\n</Item>"); code[0] == code2[0] {
		t.Error("code is not in the key")
	}
}

func TestLookCheck(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{"<Look>\n<Item id=\"a\">x</Item>\n</Look>", `<Look> wraps lines of text only: put look="y" on the row instead`},
		{"<Section title=\"s\">\n<Look>\n<Fold title=\"f\">\nx\n</Fold>\n</Look>\n</Section>", "wraps lines of text only"},
		{"<Notice id=\"n\">t\n<Look>x</Look>\n</Notice>", "cannot be inside <Notice>"},
		{"<Item id=\"a\">t\n<Look>\n<Look>x</Look>\n</Look>\n</Item>", "cannot be inside <Look>"},
		{"<Item id=\"a\">t\n<Look>\n</Look>\n</Item>", "<Look> has no text"},
		{"<Item id=\"a\">\n<Look>t</Look>\n</Item>", "not its title"},
		{"<Ask id=\"q\">q\n<Look>x</Look>\n<Option key=\"a\">a</Option>\n<Option key=\"b\">b</Option>\n</Ask>", "cannot be inside <Ask>"},
		{"<Item id=\"a\">t\n<Look k=\"v\">x</Look>\n</Item>", `no attribute "k"`},
		{"<Item id=\"a\">t\n<look>x</look>\n</Item>", "capital letter"},
		{"<Item id=\"a\">t\n<Look>x\n</Item>", "<Look> is not closed"},
	} {
		_, probs, _ := Parse(c.src)
		got := ""
		for _, p := range probs {
			got += p.Msg + "\n"
		}
		if !strings.Contains(got, c.want) {
			t.Errorf("%q: %q (want %q)", c.src, got, c.want)
		}
	}
	// Code in a Look, a Look at the top, in a Fold: fine.
	for _, src := range []string{
		"<Item id=\"a\">t\n<Look>\n<Code>\nx\n</Code>\n</Look>\n</Item>",
		"<Look>top</Look>",
		"<Fold title=\"f\">\n<Look>\n- a\n</Look>\n</Fold>",
	} {
		if _, probs, _ := Parse(src); len(probs) != 0 {
			t.Errorf("%q: %v", src, probs)
		}
	}
	// A misplaced Look still shows its lines.
	nodes, _, _ := Parse("<Notice id=\"n\">t\n<Look>x</Look>\n</Notice>")
	if len(nodes[0].Body) != 1 || nodes[0].Body[0].Text != "x" || nodes[0].Body[0].Wrap != nil {
		t.Errorf("%+v", nodes[0].Body)
	}
}

// shape is the lines of an Item's contents as read: kind, nesting, text,
// and whether each is in a Look.
func shape(t *testing.T, src string) string {
	t.Helper()
	nodes, probs, _ := Parse(src)
	if len(probs) != 0 {
		t.Fatal(src, probs)
	}
	var b strings.Builder
	var walk func(ns []*Node)
	walk = func(ns []*Node) {
		for _, n := range ns {
			fmt.Fprintf(&b, "%d/%d/%q/%v ", n.Kind, n.Level, n.Text, n.Wrap != nil)
			walk(n.Subs)
		}
	}
	walk(nodes[0].Body)
	return b.String()
}

// Lines inside a Look read the same indented under the tag or written at
// its depth: the first line's depth past the tag is taken off them all.
// Written at the tag's depth, nothing is taken off, so a tag put where a
// nested line goes keeps that line nested.
func TestLookIndentation(t *testing.T) {
	flush := "<Item id=\"a\">t\n  - one\n  <Look>\n  - two\n    - two nested\n  para\n  </Look>\n  - three\n</Item>"
	under := "<Item id=\"a\">t\n  - one\n  <Look>\n    - two\n      - two nested\n    para\n  </Look>\n  - three\n</Item>"
	if f, u := shape(t, flush), shape(t, under); f != u {
		t.Errorf("flush %s\nunder %s", f, u)
	}
	if got := shape(t, under); !strings.Contains(got, `"two"/true`) || !strings.Contains(got, `1/"two nested"/true`) {
		t.Errorf("under: %s", got)
	}
	nested := "<Item id=\"a\">t\n  - one\n    <Look>\n    - nested on purpose\n    </Look>\n  - two\n</Item>"
	if got := shape(t, nested); !strings.Contains(got, `1/"nested on purpose"/true`) {
		t.Errorf("a Look at the depth of a nested line: %s", got)
	}
}

// A Look's tags inside a line are an error, said once, and are not shown.
func TestLookInsideALine(t *testing.T) {
	for _, c := range []struct{ src, want, text string }{
		{"<Item id=\"a\" look=\"y\">> Which plan?\n  The plan is <Look>B</Look> now.\n</Item>", "wraps whole lines", "The plan is B now."},
		{"<Item id=\"a\">t\n- item <Look>new\nmore\n</Look>\n</Item>", "wraps whole lines", "item new"},
		{"<Item id=\"a\">t\n<Look>x</Look> trailing\n</Item>", "wraps whole lines", "x trailing"},
		{"<Item id=\"a\"><Look>title</Look>\nbody\n</Item>", "not its title", ""},
		{"<Item id=\"a\"><Look>title\nbody\n</Look>\n</Item>", "not its title", ""},
		{"<Door id=\"l\" path=\"x\"><Look>t</Look></Door>", "not the text of a <Door>", ""},
		{"<Section title=\"s\">\n<Look>\n<Item id=\"a\">x</Item>\n</Look>\n</Section>", "wraps lines of text only", ""},
	} {
		nodes, probs, _ := Parse(c.src)
		if len(probs) != 1 || !strings.Contains(probs[0].Msg, c.want) {
			t.Errorf("%q: %v (want one: %q)", c.src, probs, c.want)
			continue
		}
		if c.text != "" {
			got := ""
			WalkDeep(nodes, func(n *Node) {
				if strings.Contains(n.Text, c.text) && !strings.Contains(n.Text, "Look>") {
					got = n.Text
				}
			})
			if got == "" {
				t.Errorf("%q: no line %q without tags", c.src, c.text)
			}
		}
	}
	// In a code span, the tag is text.
	if _, probs, _ := Parse("<Item id=\"a\">t\nwrite `<Look>` at the start of a line\n</Item>"); len(probs) != 0 {
		t.Errorf("a tag in a code span: %v", probs)
	}
}

// A Look put at the depth of the list line above, around a nested line
// left where it was, takes the nesting away: the tag goes at the depth of
// the first line it wraps.
func TestLookTagAtTheWrongDepth(t *testing.T) {
	right := shape(t, "<Item id=\"a\">t\n- one\n  <Look>\n  - nested\n  </Look>\n- two\n</Item>")
	if !strings.Contains(right, `1/"nested"/true`) {
		t.Errorf("the tag at the nested line's depth: %s", right)
	}
	wrong := shape(t, "<Item id=\"a\">t\n- one\n<Look>\n  - nested\n</Look>\n- two\n</Item>")
	if !strings.Contains(wrong, `0/"nested"/true`) {
		t.Errorf("the tag at the list's depth: %s", wrong)
	}
}

// A Look whose lines continue the list line above it says so (not that
// it has no text).
func TestLookContinuingAListLine(t *testing.T) {
	_, probs, _ := Parse("<Item id=\"a\">t\n- two\n  <Look>\n  more para\n  </Look>\n</Item>")
	if len(probs) != 1 || !strings.Contains(probs[0].Msg, "continue the list line above it") {
		t.Errorf("%v", probs)
	}
}

// A Look written inside a list line shows the form that works; one
// opened inside a line and never closed is said once.
func TestLookInsideALineHints(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{"<Item id=\"a\">t\n- one\n- <Look>two</Look>\n</Item>", `"<Look>" / "- two" / "</Look>"`},
		{"<Item id=\"a\">t\n1. <Look>two</Look>\n</Item>", `"<Look>" / "1. two" / "</Look>"`},
		{"<Item id=\"a\">t\n- item <Look>new\nmore\n</Item>", "start of a line"},
		{"<Item id=\"a\">t\n- item <Look>new\n</Item>\n<Item id=\"b\">u</Item>", "start of a line"},
		{"- item <Look>new", "start of a line"},
	} {
		_, probs, _ := Parse(c.src)
		if len(probs) != 1 || !strings.Contains(probs[0].Msg, c.want) {
			t.Errorf("%q: %v (want one: %q)", c.src, probs, c.want)
		}
	}
}
