package viewer

import (
	"io"
	"strings"
	"testing"
	"time"

	"github.com/qawatake/pitboard/internal/report"
)

func TestTruncLongLineIsFast(t *testing.T) {
	long := plainText(strings.Repeat("あ", 300000), "")
	start := time.Now()
	got := long.trunc(70)
	if d := time.Since(start); d > time.Second {
		t.Fatalf("trunc of 300k cells took %v", d)
	}
	if got.width() > 70 || got[len(got)-1].r != '…' {
		t.Errorf("trunc = %q (width %d)", got.plain(), got.width())
	}
	if s := plainText("abc", "").trunc(3).plain(); s != "abc" {
		t.Errorf("a fitting text is kept: %q", s)
	}
	if s := plainText("abcd", "").trunc(3).plain(); s != "ab…" {
		t.Errorf("trunc(3) = %q", s)
	}
	if s := plainText("あいう", "").trunc(5).plain(); s != "あい…" && s != "あ…" {
		t.Errorf("wide trunc = %q", s)
	}
	if s := plainText("あいう", "").trunc(5); s.width() > 5 {
		t.Errorf("wide trunc too wide: %q", s.plain())
	}
}

func TestPrintable(t *testing.T) {
	s := plainText("a\nb\r\tc\x1b[2Jd\x00", "").String()
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			t.Fatalf("control character %q reaches the terminal: %q", r, s)
		}
	}
}

func TestLinkURL(t *testing.T) {
	nodes, probs, _ := report.Parse(`<Link id="pr" url="https://example.com/a?b=1">PR</Link>`)
	if len(probs) > 0 || report.ByID(nodes, "pr").URL != "https://example.com/a?b=1" {
		t.Fatalf("link: %v %+v", probs, report.ByID(nodes, "pr"))
	}
	s := plainText("ab", "").hyperlink("https://x.test/\x1b]8;;evil\x07").String()
	if !strings.HasPrefix(s, "\x1b]8;;https://x.test/]8;;evil\x1b\\ab") || !strings.HasSuffix(s, "\x1b]8;;\x1b\\") {
		t.Errorf("hyperlink = %q", s)
	}
}

// A Link's URL is a hyperlink only when it opens (page.OpensOf): an app's
// own scheme is one, javascript: is not (check refuses it, but the viewer
// still draws the report). Both are shown, to be copied.
func TestLinkURLOpensOnlyWhenItMay(t *testing.T) {
	nodes, _, _ := report.Parse("<Link id=\"t\" url=\"ghostty-tab://dependabot\">tab</Link>\n<Link id=\"j\" url=\"javascript:alert(1)\">js</Link>\n")
	a := &app{t: &term{w: 80, h: 30, out: io.Discard}, lopen: map[int]bool{}}
	line := func(id string) string {
		var b strings.Builder
		for _, r := range a.linkTarget(report.ByID(nodes, id), 0) {
			b.WriteString(r.line)
		}
		return b.String()
	}
	if s := line("t"); !strings.Contains(s, "\x1b]8;;ghostty-tab://dependabot\x1b\\") {
		t.Errorf("app scheme: no hyperlink in %q", s)
	}
	if s := line("j"); strings.Contains(s, "\x1b]8;;") || !strings.Contains(s, "javascript:alert(1)") {
		t.Errorf("javascript: %q", s)
	}
}
