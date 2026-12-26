package web

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// put writes a file of the board's files/ (made as needed).
func (f *fixture) put(name, body string) {
	f.t.Helper()
	p := filepath.Join(f.st.Dir, FilesDir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) getFile(path string, mod func(*http.Request)) (*http.Response, string) {
	f.t.Helper()
	resp := f.req("GET", path, nil, mod)
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

// A file under files/ is served: a picture and an HTML page as they are,
// Markdown rendered, each in the sandbox of FileCSP (MarkdownCSP).
func TestFilesServed(t *testing.T) {
	f := setup(t)
	f.put("a.html", "<h1>hi</h1><script>1</script>")
	f.put("pics/p.png", string(pngBytes(t)))
	f.put("note.md", "# Title\n\n- **bold** and `code`\n- [x] done\n\n<script>alert(1)</script>\n\n[bad](javascript:alert(1)) ![p](pics/p.png)\n")
	for _, c := range []struct{ path, ct, csp, has string }{
		{"/files/a.html", "text/html", FileCSP, "<script>1</script>"},
		{"/files/pics/p.png", "image/png", FileCSP, "PNG"},
		{"/files/note.md", "text/html", MarkdownCSP, `<h1 id="title">`},
	} {
		resp, body := f.getFile(f.base+c.path, nil)
		if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), c.ct) || !strings.Contains(body, c.has) {
			t.Errorf("%s: %d %s %.80q", c.path, resp.StatusCode, resp.Header.Get("Content-Type"), body)
		}
		if got := resp.Header.Get("Content-Security-Policy"); got != c.csp {
			t.Errorf("%s: CSP %q", c.path, got)
		}
		if resp.Header.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: no nosniff", c.path)
		}
	}
	_, md := f.getFile(f.base+"/files/note.md", nil)
	for _, want := range []string{"<strong>bold</strong>", "<code>code</code>", `type="checkbox" disabled checked`, "&lt;script&gt;alert(1)&lt;/script&gt;", `<img src="pics/p.png" alt="p">`} {
		if !strings.Contains(md, want) {
			t.Errorf("md lacks %q:\n%s", want, md)
		}
	}
	if strings.Contains(md, "javascript:") || strings.Contains(md, "<script>") {
		t.Errorf("md lets a script through:\n%s", md)
	}
}

// Both policies sandbox the file (an origin of its own, not the server's)
// and let it fetch nothing.
func TestFileCSPSandboxes(t *testing.T) {
	for _, csp := range []string{FileCSP, MarkdownCSP} {
		if !strings.HasPrefix(csp, "sandbox") || strings.Contains(csp, "allow-same-origin") || strings.Contains(csp, "allow-forms") || strings.Contains(csp, "allow-top-navigation") {
			t.Errorf("not sandboxed: %s", csp)
		}
		if strings.Contains(csp, "connect-src") && !strings.Contains(csp, "connect-src 'none'") || !strings.Contains(csp, "default-src 'none'") {
			t.Errorf("may fetch: %s", csp)
		}
	}
}

// Nothing outside files/ is served: no "..", no link out (to a file or a
// folder), no dot file, no folder listed; and another Host is refused.
func TestFilesStayInside(t *testing.T) {
	f := setup(t)
	f.put("ok.txt", "ok")
	f.put("sub/in.txt", "in")
	secret := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(secret, []byte("SECRET"), 0o644); err != nil {
		t.Fatal(err)
	}
	files := filepath.Join(f.st.Dir, FilesDir)
	if err := os.Symlink(secret, filepath.Join(files, "out.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Dir(secret), filepath.Join(files, "outdir")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("sub/in.txt", filepath.Join(files, "inlink.txt")); err != nil {
		t.Fatal(err)
	}
	f.put(".hidden", "HIDDEN")
	for _, p := range []string{
		"/files/out.txt", "/files/outdir/secret.txt", "/files/../report.md", "/files/%2e%2e/report.md",
		"/files/sub/..%2f..%2freport.md", "/files/.hidden", "/files/", "/files/sub", "/files/sub/", "/files//ok.txt",
		"/files/sub%5c..%5c..%5creport.md",
	} {
		resp, body := f.getFile(f.base+p, nil)
		if resp.StatusCode == 200 || strings.Contains(body, "SECRET") || strings.Contains(body, "HIDDEN") || strings.Contains(body, "<Section") {
			t.Errorf("%s: %d %.80q", p, resp.StatusCode, body)
		}
	}
	for _, p := range []string{"/files/ok.txt", "/files/sub/in.txt", "/files/inlink.txt"} {
		if resp, _ := f.getFile(f.base+p, nil); resp.StatusCode != 200 {
			t.Errorf("%s: %d", p, resp.StatusCode)
		}
	}
	if resp, _ := f.getFile(f.base+"/files/ok.txt", func(r *http.Request) { r.Host = "evil.example" }); resp.StatusCode != 403 {
		t.Errorf("another Host: %d", resp.StatusCode)
	}
	// A file of no known type is only downloaded, never shown as a page.
	f.put("x.bin", "<script>1</script>")
	resp, _ := f.getFile(f.base+"/files/x.bin", nil)
	if resp.Header.Get("Content-Type") != "application/octet-stream" || resp.Header.Get("Content-Disposition") != "attachment" {
		t.Errorf("x.bin: %s %s", resp.Header.Get("Content-Type"), resp.Header.Get("Content-Disposition"))
	}
}

func TestMarkdown(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{"## H", "<h2 id=\"h\"><a class=\"anchor\" href=\"#h\" aria-label=\"この見出しへのリンク\">##</a>H</h2>\n"},
		{"a\nb", "<p>a\nb</p>\n"},
		{"- a\n  - b\n- c", "<ul>\n<li>a\n<ul>\n<li>b\n</li>\n</ul>\n</li>\n<li>c\n</li>\n</ul>\n"},
		{"1. a\n2. b", "<ol>\n<li>a\n</li>\n<li>b\n</li>\n</ol>\n"},
		{"```go\nx := 1 < 2\n```", "<pre><code class=\"language-go\">x := <span class=\"c-number\">1</span> &lt; <span class=\"c-number\">2</span>\n</code></pre>\n"},
		{"> q", "<blockquote>\n<p>q</p>\n</blockquote>\n"},
		{"| a | b |\n|---|--:|\n| 1 | 2 |", "<table>\n<thead><tr><th>a</th><th style=\"text-align:right\">b</th></tr></thead>\n<tbody>\n<tr><td>1</td><td style=\"text-align:right\">2</td></tr>\n</tbody></table>\n"},
		{"*e* _f_ ~~g~~ snake_case_word", "<p><em>e</em> <em>f</em> <del>g</del> snake_case_word</p>\n"},
		{"see https://example.com.", "<p>see <a href=\"https://example.com\">https://example.com</a>.</p>\n"},
		{"[x](data:text/html,1) ![y](data:image/svg+xml,1)", "<p>x y</p>\n"},
		{"---", "<hr>\n"},
	} {
		if got := Markdown(c.src); got != c.want {
			t.Errorf("Markdown(%q)\n got %q\nwant %q", c.src, got, c.want)
		}
	}
}

// A Markdown file written to wear the server out does not: many unclosed
// marks render in linear time, and nesting past maxDepth is plain text
// (no stack is used up).
func TestMarkdownHostile(t *testing.T) {
	for name, src := range map[string]string{
		"marks":    strings.Repeat("*a _b ~~c ", 40000),
		"brackets": strings.Repeat("[a](", 40000) + strings.Repeat("[", 40000),
		"quotes":   strings.Repeat(">", 1<<20),
		"lists":    strings.Repeat("- ", 1<<18) + "x",
		"nested":   strings.Repeat("*_", 1<<16) + "x" + strings.Repeat("_*", 1<<16),
		"lt":       strings.Repeat("<", 1<<20),
		"details":  strings.Repeat("<details>\n", 1<<16),
		"folds":    strings.Repeat("<details>", 1<<15) + "x" + strings.Repeat("</details>", 1<<15),
		"folded":   strings.Repeat("<details>\n", 1<<15) + strings.Repeat("</details>\n", 1<<15),
		"summed":   strings.Repeat("<details><summary>", 1<<15),
		"oneline":  strings.Repeat("<details>x</details>", 1<<15),
		"quoted":   strings.Repeat("> <details>\n", 1<<16),
		// Each piece of a line must not read the line, or the next, again.
		"tabled":   strings.Repeat("<details>x</details>", 1<<13) + "|\n" + strings.Repeat("-", 1<<17) + "x",
		"spaced":   strings.Repeat("<details>x</details>", 1<<15) + strings.Repeat(" ", 1<<19),
		"parted":   strings.Repeat("<details>x</details>", 1<<15) + strings.Repeat("\ny", 1<<17),
		"hidden":   "<details><summary>`\n" + strings.Repeat("` </details><details><summary> `\n", 1<<13),
		"unsummed": strings.Repeat("<details><summary>\n</details>\n", 1<<14),
		"ticks": func() string {
			var b strings.Builder
			for n := 1500; n > 0; n-- {
				b.WriteString(strings.Repeat("`", n) + " ")
			}
			return b.String()
		}(),
	} {
		start := time.Now()
		out := Markdown(src)
		if d := time.Since(start); d > 2*time.Second {
			t.Errorf("%s: %v", name, d)
		}
		if out == "" {
			t.Errorf("%s: nothing", name)
		}
	}
}

// <details> and <summary> fold, with the Markdown in them rendered; of
// their attributes only open is kept, and any other HTML stays text.
func TestMarkdownDetails(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{"<details> <summary>Fruit (2)</summary>\n\n- a\n- b\n\n</details>",
			"<details><summary>Fruit (2)</summary>\n<ul>\n<li>a\n</li>\n<li>b\n</li>\n</ul>\n</details>\n"},
		{"<details>\n<summary>\nA **b** `c`\n</summary>\ntext\n</details>\nafter",
			"<details><summary>A <strong>b</strong> <code>c</code></summary>\n<p>text</p>\n</details>\n<p>after</p>\n"},
		{"<details><summary>s</summary>one line</details>", "<details><summary>s</summary>\n<p>one line</p>\n</details>\n"},
		{"<DETAILS class=\"x\" OPEN onclick='alert(1)'><summary style=\"y\">s</summary></DETAILS>", "<details open><summary>s</summary>\n</details>\n"},
		{"<details data-x=\"a open b\">\n\nx\n\n</details>", "<details>\n<p>x</p>\n</details>\n"},
		{"<details><summary>a</summary>\n\n<details><summary>b</summary>\n\nx\n\n</details>\n\ny\n\n</details>",
			"<details><summary>a</summary>\n<details><summary>b</summary>\n<p>x</p>\n</details>\n<p>y</p>\n</details>\n"},
		{"<details>\na\n</details><details>\nb\n</details> c", "<details>\n<p>a</p>\n</details>\n<details>\n<p>b</p>\n</details>\n<p>c</p>\n"},
		{"para\n<details>\nx\n</details>", "<p>para</p>\n<details>\n<p>x</p>\n</details>\n"},
		{"> q\n<details>\nx\n</details>", "<blockquote>\n<p>q</p>\n</blockquote>\n<details>\n<p>x</p>\n</details>\n"},
		{"<details>\n\n- <details><summary>b</summary>\n\n  x\n\n  </details>\n\n</details>",
			"<details>\n<ul>\n<li><details><summary>b</summary>\n<p>x</p>\n</details>\n</li>\n</ul>\n</details>\n"},
		{"> <details>\n> x\n> </details>", "<blockquote>\n<details>\n<p>x</p>\n</details>\n</blockquote>\n"},
		// A tag in code closes nothing and opens nothing.
		{"<details>\n\n```\n</details>\n```\n\n</details>", "<details>\n<pre><code>&lt;/details&gt;\n</code></pre>\n</details>\n"},
		{"```\n<details>\nx\n</details>\n```", "<pre><code>&lt;details&gt;\nx\n&lt;/details&gt;\n</code></pre>\n"},
		{"the `<details>` tag", "<p>the <code>&lt;details&gt;</code> tag</p>\n"},
		// What is not whole stays text.
		{"<details>\nx", "<p>&lt;details&gt;\nx</p>\n"},
		{"x\n</details>", "<p>x\n&lt;/details&gt;</p>\n"},
		{"<summary>x</summary>", "<p>&lt;summary&gt;x&lt;/summary&gt;</p>\n"},
		{"<details>\n<summary>x\n</details>", "<details>\n<p>&lt;summary&gt;x</p>\n</details>\n"},
		{"<detailsx>\n</detailsx>", "<p>&lt;detailsx&gt;\n&lt;/detailsx&gt;</p>\n"},
		// Several tags on a line.
		{"<details><summary>a</summary><details><summary>b</summary>\n\nx\n\n</details>\n\ny\n\n</details>",
			"<details><summary>a</summary>\n<details><summary>b</summary>\n<p>x</p>\n</details>\n<p>y</p>\n</details>\n"},
		{"<details><summary>a</summary>x</details><details><summary>b</summary>y</details> z",
			"<details><summary>a</summary>\n<p>x</p>\n</details>\n<details><summary>b</summary>\n<p>y</p>\n</details>\n<p>z</p>\n"},
		// Tags and fences in indented code are code.
		{"<details>\n\n    <details>\n\nend\n\n</details>", "<details>\n<pre><code>&lt;details&gt;\n</code></pre>\n<p>end</p>\n</details>\n"},
		{"<details>\n\n    </details>\n\nend\n\n</details>", "<details>\n<pre><code>&lt;/details&gt;\n</code></pre>\n<p>end</p>\n</details>\n"},
		{"    ```\n\n<details>\nx\n</details>", "<pre><code>```\n</code></pre>\n<details>\n<p>x</p>\n</details>\n"},
		// A fence left open in a quote or an item ends with it.
		{"> ```\n> x\n\n<details>\ny\n</details>", "<blockquote>\n<pre><code>x\n</code></pre>\n</blockquote>\n<details>\n<p>y</p>\n</details>\n"},
		{"- ```\n  x\n\n<details>\ny\n</details>", "<ul>\n<li><pre><code>x\n</code></pre>\n</li>\n</ul>\n<details>\n<p>y</p>\n</details>\n"},
		{"<details>```\n</details>\n```\n</details>", "<details>\n<pre><code>&lt;/details&gt;\n</code></pre>\n</details>\n"},
		{"<details>\n- a\n</details>", "<details>\n<ul>\n<li>a\n</li>\n</ul>\n</details>\n"},
		{"<details>\na \\</details> `</details>`\nb</details>", "<details>\n<p>a &lt;/details&gt; <code>&lt;/details&gt;</code>\nb</p>\n</details>\n"},
		// A tag that is text leaves the blocks around it as they were.
		{"para\n<details>\nx", "<p>para\n&lt;details&gt;\nx</p>\n"},
		{"> q\n<details> lazy", "<blockquote>\n<p>q\n&lt;details&gt; lazy</p>\n</blockquote>\n"},
		{"- a\n<details> lazy", "<ul>\n<li>a\n&lt;details&gt; lazy\n</li>\n</ul>\n"},
		// Tags whose blocks change with each one that turns into text.
		{"<details>```\n\n</details>\n\n<details>~~~\n\npara\n<details>\n<summary class=\"k\">S</summary>\nmore",
			"<p>&lt;details&gt;```</p>\n<p>&lt;/details&gt;</p>\n<p>&lt;details&gt;~~~</p>\n<p>para\n&lt;details&gt;\n&lt;summary class=&#34;k&#34;&gt;S&lt;/summary&gt;\nmore</p>\n"},
		// A tag's line ends a table; a tag that is text is a row of it.
		{"|a|b|\n|-|-|\n|1|2|\n<details><summary>x | y</summary>\n\nz\n\n</details>",
			"<table>\n<thead><tr><th>a</th><th>b</th></tr></thead>\n<tbody>\n<tr><td>1</td><td>2</td></tr>\n</tbody></table>\n<details><summary>x | y</summary>\n<p>z</p>\n</details>\n"},
		{"<details>\n\n|a|\n|-|\n|1|\n</details> x | y",
			"<details>\n<table>\n<thead><tr><th>a</th></tr></thead>\n<tbody>\n<tr><td>1</td></tr>\n</tbody></table>\n</details>\n<p>x | y</p>\n"},
		{"|a|\n|-|\n<details>|", "<table>\n<thead><tr><th>a</th></tr></thead>\n<tbody>\n<tr><td>&lt;details&gt;</td></tr>\n</tbody></table>\n"},
		// A tag in the code of a summary, or in code over a line break.
		{"<details><summary>The `</details>` tag</summary>\n\nx\n\n</details>",
			"<details><summary>The <code>&lt;/details&gt;</code> tag</summary>\n<p>x</p>\n</details>\n"},
		{"<details><summary>The `<details>` tag</summary>\n\nx\n\n</details>",
			"<details><summary>The <code>&lt;details&gt;</code> tag</summary>\n<p>x</p>\n</details>\n"},
		{"<details><summary>a ` b \\</summary>\nx `c`\n</details>", "<details><summary>a ` b \\</summary>\n<p>x <code>c</code></p>\n</details>\n"},
		{"<details>\na `x\ny </details> z` b\n</details>", "<details>\n<p>a <code>x y &lt;/details&gt; z</code> b</p>\n</details>\n"},
		// Other HTML is text, in a fold and in its summary too.
		{"<details><summary><img src=x onerror=alert(1)></summary>\n<script>alert(1)</script>\n</details>",
			"<details><summary>&lt;img src=x onerror=alert(1)&gt;</summary>\n<p>&lt;script&gt;alert(1)&lt;/script&gt;</p>\n</details>\n"},
	} {
		if got := Markdown(c.src); got != c.want {
			t.Errorf("Markdown(%q)\n got %q\nwant %q", c.src, got, c.want)
		}
	}
}

// Tags that do not settle in foldPasses are all text, and none is lost.
func TestMarkdownDetailsUnsettled(t *testing.T) {
	const n = foldPasses
	got := Markdown(strings.Repeat("<details>```\n\n</details>\n\n<details>~~~\n\n", n) + "<details>\nx\n</details>")
	if strings.Contains(got, "<details") || strings.Count(got, "&lt;details&gt;") != 2*n+1 || strings.Count(got, "&lt;/details&gt;") != n+1 {
		t.Errorf("got %q", got)
	}
}

// What help browser says a file's URL is resolves on the server.
func TestFilesURLAsHelpSays(t *testing.T) {
	f := setup(t)
	f.put("design.png", string(pngBytes(t)))
	// The board's URL as serve prints it, then files/ and the name.
	u := f.s.BoardURL(f.s.idOf(f.st)) + "files/design.png"
	resp, err := http.Get(strings.Replace(u, "http://127.0.0.1:"+strings.Split(f.host, ":")[1], f.ts.URL, 1))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Errorf("%s: %d", u, resp.StatusCode)
	}
}

// What is drawn after mo: colored code, alerts, front matter, and heading
// ids (unique, as GitHub makes them).
func TestMarkdownRich(t *testing.T) {
	for _, c := range []struct {
		src  string
		want []string
	}{
		{"```go\n// c\nfunc f() string { return \"s\" }\n```", []string{
			`<span class="c-comment">// c</span>`, `<span class="c-keyword">func</span>`, `<span class="c-builtin">string</span>`, `<span class="c-string">&#34;s&#34;</span>`}},
		{"```sh\npitboard set x --in Decided # c\n```", []string{`<span class="c-keyword">--in</span>`, `<span class="c-comment"># c</span>`}},
		{"```diff\n-a\n+b\n```", []string{`<span class="c-del">-a</span>`, `<span class="c-add">+b</span>`}},
		{"```py\nx = '<b>'\n```", []string{`<span class="c-string">&#39;&lt;b&gt;&#39;</span>`}},
		{"```nope\nif x\n```", []string{`<code class="language-nope">if x`}},
		{"> [!WARNING]\n> careful", []string{`<div class="alert alert-warning"><p class="alert-title">Warning</p>`, "<p>careful</p>"}},
		{"> [!BOGUS]\n> x", []string{"<blockquote>"}},
		{"---\ntitle: x\n---\n# A", []string{`<details class="front">`, `<span class="c-keyword">title</span>: x`, `<h1 id="a">`}},
		{"```yaml\nname: pitboard # c\ntags:\n  - a: true\nurl: http://x\n```", []string{
			`<span class="c-keyword">name</span>: pitboard <span class="c-comment"># c</span>`, `<span class="c-keyword">tags</span>:`,
			`- <span class="c-keyword">a</span>: <span class="c-builtin">true</span>`, `<span class="c-keyword">url</span>: http://x`}},
		{"```json\n{\"k\": \"v\"}\n```", []string{`<span class="c-keyword">&#34;k&#34;</span>: <span class="c-string">&#34;v&#34;</span>`}},
		{"```toml\n[tool]\nname = \"x\"\n```", []string{`<span class="c-keyword">[tool]</span>`, `<span class="c-keyword">name</span> = <span class="c-string">`}},
		{"# Same\n# Same\n# 見出し **太字**", []string{`id="same"`, `id="same-1"`, `id="見出し-太字"`}},
	} {
		got := Markdown(c.src)
		for _, w := range c.want {
			if !strings.Contains(got, w) {
				t.Errorf("Markdown(%q) lacks %q:\n%s", c.src, w, got)
			}
		}
	}
}

// A file's page has pitboard's icon: Markdown names it, and an HTML page
// that names none gets it from /favicon.ico.
func TestFilesFavicon(t *testing.T) {
	f := setup(t)
	f.put("n.md", "# x")
	if _, body := f.getFile(f.base+"/files/n.md", nil); !strings.Contains(body, `<link rel="icon" href="/favicon.svg"`) {
		t.Errorf("md names no icon:\n%s", body)
	}
	resp, body := f.getFile("/favicon.ico", nil)
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/svg+xml" || !strings.Contains(body, "<svg") {
		t.Errorf("/favicon.ico: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
}

// Each heading starts with a link to itself showing its level as #s
// (h1 "#" ... h6 "######"); the heading's text, id and the page title
// are as without the marker.
func TestMarkdownHeadingMarker(t *testing.T) {
	h := func(n int, id, text string) string {
		return fmt.Sprintf(`<h%d id="%s"><a class="anchor" href="#%s" aria-label="この見出しへのリンク">%s</a>%s</h%d>`, n, id, id, strings.Repeat("#", n), text, n)
	}
	for n := 1; n <= 6; n++ {
		src := strings.Repeat("#", n) + " A"
		if got, want := Markdown(src), h(n, "a", "A")+"\n"; got != want {
			t.Errorf("Markdown(%q)\n got %q\nwant %q", src, got, want)
		}
	}
	for _, c := range []struct{ src, want string }{
		{"####### A", "<p>####### A</p>\n"},
		{"#A", "<p>#A</p>\n"},
		{"\\# A", "<p># A</p>\n"},
		{"##", h(2, "", "") + "\n"},
		{"## foo ##", h(2, "foo", "foo") + "\n"},
		{"## foo ###   ", h(2, "foo", "foo") + "\n"},
		{"## foo#", h(2, "foo", "foo#") + "\n"},
		{"## C# tips", h(2, "c-tips", "C# tips") + "\n"},
		{"   ### indented", h(3, "indented", "indented") + "\n"},
		{"    ### code", "<pre><code>### code\n</code></pre>\n"},
		{"## **Bold** `code` [link](https://x.test) ~~s~~", h(2, "bold-code-linkhttpsxtest-s", `<strong>Bold</strong> <code>code</code> <a href="https://x.test">link</a> <del>s</del>`) + "\n"},
		{"# Dup\n# Dup\n## Dup", h(1, "dup", "Dup") + "\n" + h(1, "dup-1", "Dup") + "\n" + h(2, "dup-2", "Dup") + "\n"},
		{"- item\n\n  ## In list", "<ul>\n<li><p>item</p>\n" + h(2, "in-list", "In list") + "\n</li>\n</ul>\n"},
		{"> ## In quote", "<blockquote>\n" + h(2, "in-quote", "In quote") + "\n</blockquote>\n"},
		{"> [!NOTE]\n> ### In alert", "<div class=\"alert alert-note\"><p class=\"alert-title\">Note</p>\n" + h(3, "in-alert", "In alert") + "\n</div>\n"},
		{"```\n# not a heading\n```", "<pre><code># not a heading\n</code></pre>\n"},
		{"Foo\n===", "<p>Foo\n===</p>\n"},
		{"Bar\n---", "<p>Bar</p>\n<hr>\n"},
		{"## <script>x</script>", h(2, "scriptxscript", "&lt;script&gt;x&lt;/script&gt;") + "\n"},
	} {
		if got := Markdown(c.src); got != c.want {
			t.Errorf("Markdown(%q)\n got %q\nwant %q", c.src, got, c.want)
		}
	}
	for _, c := range []struct{ src, want string }{
		{"# Using C#", "<title>Using C#</title>"},
		{"###### deep", "<title>n.md</title>"},
	} {
		if page, _ := MarkdownPage("n.md", c.src); !strings.Contains(page, c.want) {
			t.Errorf("%q: no %s", c.src, c.want)
		}
	}
	// Always visible and inline (not in the left gutter), muted until the
	// heading is hovered or the link focused, and left out of a copy.
	for _, want := range []string{
		"a.anchor{margin-right:.4em;color:var(--muted);text-decoration:none;font-weight:400;user-select:none;",
		"h6:hover a.anchor,a.anchor:focus{color:var(--fg)}",
	} {
		if !strings.Contains(markdownCSS, want) {
			t.Errorf("markdownCSS lacks %q", want)
		}
	}
	_, rule, ok := strings.Cut(markdownCSS, "a.anchor{")
	rule, _, closed := strings.Cut(rule, "}")
	if !ok || !closed {
		t.Fatalf("markdownCSS has no a.anchor{...} rule")
	}
	for _, bad := range []string{"position:absolute", "opacity:0"} {
		if strings.Contains(rule, bad) {
			t.Errorf("a.anchor has %s", bad)
		}
	}
}

// A Markdown page is titled by its first heading of level 1 or 2 (marks
// dropped), else by the file's name.
func TestMarkdownTitle(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{"### small\n## **Plan** & co\n# Later", "<title>Plan &amp; co</title>"},
		{"```\n# not a heading\n```\ntext", "<title>n.md</title>"},
		{"---\ntitle: y\n---\n# Top", "<title>Top</title>"},
	} {
		if page, _ := MarkdownPage("n.md", c.src); !strings.Contains(page, c.want) {
			t.Errorf("%q: no %s", c.src, c.want)
		}
	}
}

// A fenced code block keeps its tabs (copied as written); elsewhere a tab
// is 4 spaces wide.
func TestMarkdownTabs(t *testing.T) {
	got := Markdown("```make\nall:\n\tgo build\n```\n\n\tindented")
	if !strings.Contains(got, "all:\n\tgo build") {
		t.Errorf("tab lost in a fence:\n%q", got)
	}
	if !strings.Contains(got, "<pre><code>indented\n</code></pre>") {
		t.Errorf("a tab outside a fence is not an indent:\n%q", got)
	}
}

func TestMarkdownEdges(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{"# Using C#", `<h1 id="using-c">`},
		{"# Using C#", "Using C#</h1>"},
		{"## Title ##", "Title</h2>"},
		{"```npm ci``` then run\n\n# After", `<h1 id="after">`},
		{"```npm ci``` then run", "<p><code>npm ci</code> then run</p>"},
	} {
		if got := Markdown(c.src); !strings.Contains(got, c.want) {
			t.Errorf("Markdown(%q) lacks %q:\n%s", c.src, c.want, got)
		}
	}
}
