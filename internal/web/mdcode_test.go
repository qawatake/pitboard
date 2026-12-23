package web

import (
	"html"
	"regexp"
	"slices"
	"testing"

	"github.com/qawatake/pitboard/internal/page"
)

var reTag = regexp.MustCompile(`<[^>]*>`)

// Coloring a block never changes its text: with the tags taken off,
// highlight gives the source, escaped, for every language it knows.
func TestHighlightKeepsText(t *testing.T) {
	langs := []string{"", "nope", "diff", "patch", "SH"}
	langs = append(langs, page.ShellLangs...)
	for l := range codeLangs {
		langs = append(langs, l)
	}
	slices.Sort(langs)
	codes := []string{
		"",
		"ls",
		"ls\nmake x",
		"ls -l # list",
		"\n",
		"ls\n\n\nmake\n",
		"\n\necho x\n\n",
		"   ",
		"  \n\t\n ",
		"a < b && c > d & e",
		"<script>alert('x')</script> &amp; \"q\"",
		"if x == 1.5 { return \"a<b\" } // <c>",
		"\"not closed",
		"echo 'not closed\nls\n",
		"`not closed\nx",
		"/* not closed\nx",
		"\"ends in a backslash\\",
		"cat <<EOF\n<b>\n\nEOF\nls",
		"key: value\n- \"k\": 'v' # c\n[table]\nk = 1\n{\"a\": null}",
		"+++ b\n--- a\n@@ -1 +1 @@\n+x < y\n-x\n z",
		"答え \"答え\" # 札\n鍵: 値",
		"a\r\nb\r\n",
		"ls \xff\xfe x",
		"echo \"\xff\" # \xe3\x81",
	}
	// Each invalid byte may come back as U+FFFD (see page.CodeLines).
	valid := func(s string) string { return string([]rune(s)) }
	for _, lang := range langs {
		for _, code := range codes {
			got := valid(reTag.ReplaceAllString(highlight(lang, code), ""))
			if want := valid(html.EscapeString(code)); got != want {
				t.Errorf("highlight(%q, %q) without its tags = %q, want %q", lang, code, got, want)
			}
		}
	}
}

// A shell block with nothing to color is still drawn, as plain text.
func TestHighlightShellUncolored(t *testing.T) {
	if got, want := highlight("sh", "ls\nmake <x>"), "ls\nmake &lt;x&gt;"; got != want {
		t.Errorf("highlight = %q, want %q", got, want)
	}
}
