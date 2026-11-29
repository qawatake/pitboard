package viewer

import (
	"errors"
	"os"
	"strings"
	"testing"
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
<Link id="u" url="https://example.com/owner/repo/pull/12345/files/and/more/and/more">PR</Link>
<Link id="p" path="docs/x.md">パス</Link>
</Section>
`

// g on a Link with a URL: the digit before its title, 1 ↗ in the list;
// the digit hands the URL to the OS (startOpen) and nothing moves, nor is
// it remembered for g -. A command that cannot start is said.
func TestLinkDigitOpensItsURL(t *testing.T) {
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

	// A path's Link: no digit, nothing to open.
	a.msg = ""
	pv.cur = "p"
	a.handle(key{r: 'g'})
	if len(a.jumpLinks) != 0 {
		t.Errorf("a path's Link has links %+v", a.jumpLinks)
	}
}
