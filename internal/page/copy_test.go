package page

import (
	"testing"
)

const copySrc = "<Title>`t`</Title>\n" +
	"<Section title=\"s\">\n" +
	"  <Item id=\"a\">`x` と `y`\n" +
	"    中身の `z`\n" +
	"    <Code>\n" +
	"    a\n" +
	"    \tb\n" +
	"    </Code>\n" +
	"  </Item>\n" +
	"  <Ask id=\"q\">どれ\n" +
	"    <Option key=\"a\">`one`</Option>\n" +
	"    <Option key=\"b\">two</Option>\n" +
	"  </Ask>\n" +
	"</Section>\n" +
	"<Fold title=\"f\">\n" +
	"  `fold の中`\n" +
	"  <Item id=\"in\">`別の行`</Item>\n" +
	"</Fold>\n"

func texts(cs []Code) []string {
	var out []string
	for _, c := range cs {
		out = append(out, c.Letter+":"+c.Text)
	}
	return out
}

// CodesOf: a row's code is its title's, then its contents' (Inner), a
// Code block's lines joined as written; a part in a Fold is a row of its
// own. ShownCodes leaves the contents out of a closed row and letters
// the rest.
func TestCodesOf(t *testing.T) {
	b := open(t, copySrc)
	a := find(b.Page(false).Things, "a")
	if got := texts(ShownCodes(a.Codes, true)); len(got) != 4 || got[0] != "a:x" || got[1] != "b:y" || got[2] != "c:z" || got[3] != "d:a\n\tb" {
		t.Errorf("open: %q", got)
	}
	if got := texts(ShownCodes(a.Codes, false)); len(got) != 2 || got[1] != "b:y" {
		t.Errorf("closed: %q", got)
	}
	if a.Codes[3].Span != -1 || a.Codes[0].Span != 0 || a.Codes[1].Span != 1 || !a.Codes[2].Inner || a.Codes[0].Inner {
		t.Errorf("codes %+v", a.Codes)
	}
	// A line of the contents: its own code only.
	if c := a.Body[0]; len(c.Codes) != 1 || c.Codes[0].Text != "z" || c.Codes[0].Inner {
		t.Errorf("content line: %+v", c.Codes)
	}
	q := find(b.Page(false).Things, "q")
	if got := texts(ShownCodes(q.Codes, true)); len(got) != 1 || got[0] != "a:one" {
		t.Errorf("Ask: %q", got)
	}
	var fold *Thing
	for _, th := range b.Page(false).Things {
		if th.Kind == KindFold {
			fold = th
		}
	}
	if fold == nil {
		t.Fatal("no Fold")
	}
	if got := texts(ShownCodes(fold.Codes, true)); len(got) != 1 || got[0] != "a:fold の中" {
		t.Errorf("Fold: %q", got)
	}
	if MsgCopied("a\nb\nc") != "コピーしました (3 行)" || MsgCopied("x") != "コピーしました (1 行)" {
		t.Error(MsgCopied("a\nb\nc"))
	}
}

// A shell Code block is given to the screens in colored runs (CodeLines);
// what y copies is still its lines as written.
func TestCodesOfShellBlock(t *testing.T) {
	b := open(t, "<Item id=\"sh\">流す\n  <Code lang=\"sh\">\n  # build\n  \techo \"$X\" | grep -v x\n  </Code>\n</Item>\n")
	it := find(b.Page(false).Things, "sh")
	if len(it.Body) != 1 || len(it.Body[0].CodeLines) == 0 {
		t.Fatalf("not colored: %+v", it.Body)
	}
	cs := ShownCodes(it.Codes, true)
	if want := "# build\n\techo \"$X\" | grep -v x"; len(cs) != 1 || cs[0].Text != want {
		t.Errorf("codes %+v, want %q", cs, want)
	}
}

// A line of text in no part (a paragraph) with two code spans: both
// lettered, so y can pick one.
func TestCodesOfParagraph(t *testing.T) {
	b := open(t, "<Title>t</Title>\n<Section title=\"s\">\n`make` か `make i` で入れる。\n</Section>\n")
	var para *Thing
	for _, th := range b.Page(false).Things {
		for _, k := range th.Kids {
			if k.Kind == KindPara {
				para = k
			}
		}
	}
	if para == nil {
		t.Fatal("no paragraph")
	}
	if got := texts(ShownCodes(para.Codes, false)); len(got) != 2 || got[0] != "a:make" || got[1] != "b:make i" {
		t.Errorf("paragraph: %q", got)
	}
}
