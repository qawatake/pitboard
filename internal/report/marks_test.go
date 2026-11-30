package report

import (
	"strings"
	"testing"
)

func TestInvalidInlineMarksStayLiteral(t *testing.T) {
	for _, src := range []string{
		"<em>[jump](#none)</em>", "<bad>x</warn>", "</quiet>", "<warn>outer <bad>inner</bad></warn>",
		"text **<bad>failed</bad>**", "[<ok>pass</ok>](#none)", "<ok>**yes**</ok>",
		"<quiet>2 < 3</quiet>", "<quiet>text <Look>more</Look></quiet>", "<bad>[link](file:///x)</bad>",
		"<ok>one\n[jump](#none)\ntwo</ok>",
	} {
		ns, probs, warns, err := ParseWithWarnings("<Item id=\"x\">title\n" + src + "\n</Item>")
		if err != nil || len(probs) != 0 || len(warns) != 1 || warns[0].Line != 2 {
			t.Errorf("%q: problems %v warnings %v err %v", src, probs, warns, err)
			continue
		}
		body := ns[0].Body[0].Text
		if PlainOf(body) != src || len(InlineLinks(body)) != 0 || len(Jumps(body)) != 0 {
			t.Errorf("%q shown %q, links %v", src, PlainOf(body), InlineLinks(body))
		}
	}
}

func TestMarkBoundaries(t *testing.T) {
	src := "<Item id=\"x\"><ok>title</ok>\n<Look><bad>body</bad>\n</Look>\n</Item>\n**<kbd>cmd+2</kbd>**\n\n`<unknown>literal</unknown>`\n<Code>\n<em>[x](#none)</em>\n</Code>"
	ns, probs, warns, err := ParseWithWarnings(src)
	if err != nil || len(probs)+len(warns) != 0 {
		t.Fatalf("%v %v %v", err, probs, warns)
	}
	if ns[0].Title() != "title" || PlainOf(ns[0].Body[0].Text) != "body" || !ns[1].Head || Pieces(ns[1].InlineText())[0].Kind != PieceKey || PlainOf(ns[2].Text) != "<unknown>literal</unknown>" {
		t.Fatalf("nodes %+v", ns)
	}
	_, probs, warns, _ = ParseWithWarnings("<Item id=\"x\">text</item>\n</Item>")
	if len(probs) != 2 || len(warns) != 0 || !strings.Contains(probs[0].Msg, "capital letter") {
		t.Errorf("wrong-case closers: %v, %v", probs, warns)
	}
}

func TestInvalidMarkExtent(t *testing.T) {
	for _, src := range []string{
		"<item-card>[jump](#missing)</item-card>",
		"text **<bad>**[jump](#missing)</bad>",
		"<bad>before\n\n[jump](#missing)\n\nafter</bad>",
		"<bad>before\n- [jump](#missing)\nafter</bad>",
	} {
		ns, probs, warns, err := ParseWithWarnings(src + " [kept](#target)\n\n<Item id=\"target\">target</Item>")
		if err != nil || len(probs) != 0 || len(warns) != 1 || len(ns) != 2 {
			t.Fatalf("%q: %v %v %v, nodes %d", src, probs, warns, err, len(ns))
		}
		got := InlineLinks(ns[0].Text)
		if PlainOf(ns[0].Text) != src+" kept" || len(got) != 1 || got[0].URL != "#target" {
			t.Errorf("%q: shown %q, links %v", src, PlainOf(ns[0].Text), got)
		}
	}
	src := "<ok>unclosed\n[next](#target)\n<Item id=\"target\">target</Item>\n</item>"
	ns, probs, warns, err := ParseWithWarnings(src)
	if err != nil || len(warns) != 1 || len(probs) != 2 || len(InlineLinks(ns[0].Text)) != 1 || ns[1].ID != "target" {
		t.Fatalf("unclosed mark hid ordinary text or part diagnostics: %v %v %v", probs, warns, err)
	}
}

func TestMalformedMarksRespectCodeAndListSource(t *testing.T) {
	for _, literal := range []string{
		"<bad>`</bad>` [jump](#missing)</bad>",
		"<bad>`<bad>` [jump](#missing)</bad>",
		"<bad>first  \n    `</bad>` [jump](#missing)  \n  </bad>",
		"<bad>first  \n    `<bad>` [jump](#missing)  \n  </bad>",
	} {
		for _, prefix := range []string{"", "1. ", "- "} {
			src := prefix + literal + " [next](#target)\n<Item id=\"target\">target</Item>\n<Item id=\"last\">last</Item>"
			ns, probs, warns, err := ParseWithWarnings(src)
			if err != nil || len(probs) != 0 || len(warns) != 1 || len(ns) != 3 {
				t.Fatalf("%q: errors %v %v, warnings %v, nodes %d", src, err, probs, warns, len(ns))
			}
			n := ns[0]
			if p := PlainOf(n.Text); p != literal+" next" {
				t.Errorf("%q displayed %q", src, p)
			}
			if prefix != "" && n.Kind != KindPlain || prefix == "1. " && n.Num != "1." {
				t.Errorf("lost list marker %q: %+v", prefix, n)
			}
			if links := InlineLinks(n.Text); len(links) != 1 || links[0].URL != "#target" {
				t.Errorf("%q got links %+v", src, links)
			}
			if ns[1].ID != "target" || ns[2].ID != "last" {
				t.Errorf("lost following parts: %+v", ns)
			}
		}
	}
}
