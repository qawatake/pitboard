package board

import (
	"testing"

	"github.com/qawatake/pitboard/internal/report"
)

// A look="y" Item's unread key is what its row says, not its contents:
// the AI shows a change in them with <Look>.
func TestViewKeyLeavesOutContents(t *testing.T) {
	key := func(src string) string {
		nodes, probs, _ := report.Parse(src)
		if len(probs) != 0 {
			t.Fatal(src, probs)
		}
		return ViewKey(nodes[0])
	}
	base := key("<Item id=\"a\" look=\"y\">t\nold\n</Item>")
	if k := key("<Item id=\"a\" look=\"y\">t\nnew\n<Look>more</Look>\n</Item>"); k != base {
		t.Errorf("contents changed the key: %q != %q", k, base)
	}
	for _, src := range []string{
		"<Item id=\"a\" look=\"y\">u\nold\n</Item>",
		"<Item id=\"a\" look=\"y\" state=\"doing\">t\nold\n</Item>",
		"<Item id=\"a\" look=\"y\" status=\"s\">t\nold\n</Item>",
		"<Item id=\"a\" look=\"y\" note=\"n\">t\nold\n</Item>",
	} {
		if key(src) == base {
			t.Errorf("%q: the key did not change", src)
		}
	}
	// A Fold's is still all it holds.
	if key("<Fold title=\"f\" look=\"y\">\nold\n</Fold>") == key("<Fold title=\"f\" look=\"y\">\nnew\n</Fold>") {
		t.Error("a Fold's key leaves out what it holds")
	}
}

// A removed row with a Look the person has not read is warned of as
// look="y" is; read, or the Look alone removed, it is not.
func TestRemovedUnreadLook(t *testing.T) {
	st := testStore(t)
	src := "<Item id=\"a\">答え\n<Look>直した所</Look>\n</Item>\n<Item id=\"b\">読んだ答え\n<Look>読んだ所</Look>\n</Item>\n<Item id=\"c\">残る行\n<Look>消える所</Look>\n</Item>\n"
	writeReport(t, st, src)
	if w := st.Removed(); len(w) != 0 {
		t.Fatalf("nothing removed yet: %q", w)
	}
	nodes, _, _ := report.Parse(src)
	st.AddViewed([]string{HashKey(report.LooksIn(report.ByID(nodes, "b"))[0].Key)})
	writeReport(t, st, "<Item id=\"c\">残る行</Item>\n")
	w := st.Removed()
	want := `warning: row "a" (答え) was removed but the person has not hidden or answered it`
	if len(w) != 1 || w[0] != want {
		t.Fatalf("warnings %q", w)
	}
}
