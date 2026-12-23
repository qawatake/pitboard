package web

import (
	"html"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// A small Markdown renderer for a board's files (no dependency): headings,
// paragraphs, lists (nested, with [ ] and [x]), quotes, fenced code, rules,
// tables, <details> with its <summary> (mddetails.go), and inline code,
// emphasis, strike, links and pictures. Any other HTML in the source is
// shown as text, never passed through; a link goes only to http, https,
// mailto or a relative address.

// MarkdownPage is src rendered as a whole HTML page, and whether it loads a
// script (a code block's copy button, Mermaid for a diagram: then it is
// served with MarkdownScriptCSP). Its title is its first heading of level
// 1 or 2, else name (the file's).
func MarkdownPage(name, src string) (string, bool) {
	body, heading := markdown(src)
	title := name
	if heading != "" {
		title = heading
	}
	var b strings.Builder
	b.WriteString("<!DOCTYPE html>\n<html><head><meta charset=\"utf-8\">\n<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n<link rel=\"icon\" href=\"/favicon.svg\" type=\"image/svg+xml\">\n<title>")
	b.WriteString(html.EscapeString(title))
	b.WriteString("</title>\n<style>")
	b.WriteString(markdownCSS)
	b.WriteString("</style></head>\n<body><main>\n")
	b.WriteString(body)
	diagram := strings.Contains(body, `<pre class="mermaid">`)
	code := strings.Contains(body, "<pre><code")
	if code {
		b.WriteString(`<script src="` + MdJSPath + `copy.js"></script>` + "\n")
	}
	if diagram {
		b.WriteString(`<script src="` + MdJSPath + `mermaid.min.js"></script><script src="` + MdJSPath + `mermaid-init.js"></script>` + "\n")
	}
	b.WriteString("</main></body></html>\n")
	return b.String(), code || diagram
}

const markdownCSS = `
:root{color-scheme:light dark;--fg:#1f2328;--bg:#fff;--muted:#59636e;--line:#d1d9e0;--code:#f6f8fa;--link:#0969da;--c-keyword:#8959a8;--c-builtin:#3e999f;--c-string:#718c00;--c-comment:#8e908c;--c-number:#f5871f;--c-add:#1a7f37;--c-del:#cf222e}
@media (prefers-color-scheme:dark){:root{--fg:#e6edf3;--bg:#0d1117;--muted:#9198a1;--line:#3d444d;--code:#161b22;--link:#4493f8;--c-keyword:#b294bb;--c-builtin:#8abeb7;--c-string:#b5bd68;--c-comment:#969896;--c-number:#de935f;--c-add:#3fb950;--c-del:#f85149}}
body{margin:0;background:var(--bg);color:var(--fg);font:16px/1.6 -apple-system,BlinkMacSystemFont,"Hiragino Sans","Segoe UI",sans-serif}
main{max-width:860px;margin:0 auto;padding:32px 24px 64px;overflow-wrap:anywhere}
h1,h2{border-bottom:1px solid var(--line);padding-bottom:.3em}
h1,h2,h3,h4,h5,h6{margin:1.4em 0 .6em;line-height:1.3}
a{color:var(--link)}
code{font:.9em ui-monospace,SFMono-Regular,Menlo,monospace;background:var(--code);padding:.15em .35em;border-radius:4px}
pre{background:var(--code);padding:14px 16px;border-radius:6px;overflow:auto;line-height:1.45;tab-size:4}
pre code{background:none;padding:0}
pre.mermaid{background:none;text-align:center}
pre{position:relative}
button.copy{position:absolute;top:8px;right:8px;display:flex;align-items:center;justify-content:center;width:32px;height:32px;padding:0;border:1px solid var(--line);border-radius:6px;background:var(--bg);color:var(--muted);cursor:pointer;opacity:0;transition:opacity .15s}
button.copy:hover{color:var(--fg)}
button.copy.done{color:var(--c-add);border-color:var(--c-add)}
pre:hover button.copy,button.copy:focus{opacity:1}
blockquote{margin:0 0 1em;padding:0 1em;color:var(--muted);border-left:.25em solid var(--line)}
table{border-collapse:collapse;margin:0 0 1em;display:block;overflow:auto}
th,td{border:1px solid var(--line);padding:6px 12px}
th{background:var(--code)}
img{max-width:100%}
hr{border:0;border-top:1px solid var(--line);margin:1.5em 0}
li.task{list-style:none}
h1,h2,h3,h4,h5,h6{position:relative}
a.anchor{position:absolute;left:-1em;width:1em;color:var(--muted);text-decoration:none;opacity:0;font-weight:400}
h1:hover a.anchor,h2:hover a.anchor,h3:hover a.anchor,h4:hover a.anchor,h5:hover a.anchor,h6:hover a.anchor,a.anchor:focus{opacity:1}
.c-keyword{color:var(--c-keyword)}.c-builtin{color:var(--c-builtin)}.c-string{color:var(--c-string)}.c-comment{color:var(--c-comment)}.c-number{color:var(--c-number)}
.c-add{color:var(--c-add)}.c-del{color:var(--c-del)}.c-meta{color:var(--muted)}
.alert{margin:0 0 1em;padding:.5em 1em;border-left:.25em solid var(--al)}
.alert>:last-child{margin-bottom:0}
.alert-title{margin:0 0 .3em;font-weight:600;color:var(--al)}
.alert-note{--al:#0969da}.alert-tip{--al:#1a7f37}.alert-important{--al:#8250df}.alert-warning{--al:#9a6700}.alert-caution{--al:#cf222e}
details{margin:0 0 1em}
details>summary{cursor:pointer}
details[open]>summary{margin-bottom:.6em}
details.front{color:var(--muted)}
details.front summary{font-size:.9em}
@media (prefers-color-scheme:dark){.alert-note{--al:#4493f8}.alert-tip{--al:#3fb950}.alert-important{--al:#ab7df8}.alert-warning{--al:#d29922}.alert-caution{--al:#f85149}}
li.task input{margin:0 .4em 0 -1.3em}
`

// mdOut is the HTML being written, and the heading ids given so far.
type mdOut struct {
	strings.Builder
	slugs map[string]int
	// title is the text of the first heading of level 1 or 2.
	title string
}

// Markdown renders src to HTML (the body only).
func Markdown(src string) string {
	body, _ := markdown(src)
	return body
}

// markdown is Markdown, and the text of src's first heading of level 1 or
// 2 ("" none).
func markdown(src string) (string, string) {
	src = strings.ReplaceAll(src, "\r\n", "\n")
	b := &mdOut{slugs: map[string]int{}}
	lines := expandTabs(strings.Split(src, "\n"))
	// YAML front matter (--- ... --- at the very top): shown folded.
	if len(lines) > 1 && strings.TrimRight(lines[0], " ") == "---" {
		for k := 1; k < len(lines); k++ {
			if t := strings.TrimRight(lines[k], " "); t == "---" || t == "..." {
				b.WriteString(`<details class="front"><summary>front matter</summary><pre><code>`)
				b.WriteString(highlight("yaml", strings.Join(lines[1:k], "\n")))
				b.WriteString("\n</code></pre></details>\n")
				lines = lines[k+1:]
				break
			}
		}
	}
	renderBlocks(b, lines, false, 0)
	return b.String(), b.title
}

// slug is the id of a heading of text, as GitHub makes it: lower case,
// spaces as -, other marks dropped; a second one gets -1, and so on.
func (b *mdOut) slug(text string) string {
	var sb strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(text)) {
		switch {
		case r == ' ' || r == '-':
			sb.WriteRune('-')
		case r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Mn, r):
			sb.WriteRune(r)
		}
	}
	id := sb.String()
	n := b.slugs[id]
	b.slugs[id]++
	if n > 0 {
		id += "-" + strconv.Itoa(n)
	}
	return id
}

// alertKinds are GitHub's alerts (> [!NOTE]), with the words shown.
var alertKinds = map[string]string{"NOTE": "Note", "TIP": "Tip", "IMPORTANT": "Important", "WARNING": "Warning", "CAUTION": "Caution"}

var reAlert = regexp.MustCompile(`^\[!([A-Za-z]+)\]\s*$`)

// plainText is s without its inline marks, for a heading's id.
func plainText(s string) string {
	return strings.Map(func(r rune) rune {
		if strings.ContainsRune("`*~[]()!<>", r) {
			return -1
		}
		return r
	}, s)
}

var (
	reHeading  = regexp.MustCompile(`^ {0,3}(#{1,6})(?:[ \t]+(.*?))?(?:[ \t]+#+)?[ \t]*$`)
	reRule     = regexp.MustCompile(`^ {0,3}((?:-[ \t]*){3,}|(?:\*[ \t]*){3,}|(?:_[ \t]*){3,})$`)
	reFenceAny = regexp.MustCompile("^( {0,3})(```+|~~~+)[ \t]*([^`\\s]*)")
	reItem     = regexp.MustCompile(`^( *)([-*+]|\d{1,9}[.)])( +|$)`)
	reTableSep = regexp.MustCompile(`^ *\|? *:?-+:? *(\| *:?-+:? *)*\|? *$`)
	reTask     = regexp.MustCompile(`^\[([ xX])\] `)
)

// expandTabs makes each tab 4 spaces, for the widths of indents and
// lists, except inside a fenced code block: its text is shown and copied
// as written (a Makefile's recipe needs its tab, Go code its gofmt tabs).
func expandTabs(lines []string) []string {
	fence := ""
	for i, l := range lines {
		if fence != "" {
			t := strings.TrimLeft(l, " \t")
			if strings.HasPrefix(t, fence) && strings.Trim(t, fence[:1]+" \t") == "" {
				fence = ""
			}
			continue
		}
		l = strings.ReplaceAll(l, "\t", "    ")
		lines[i] = l
		if m := fenceOpen(l); m != nil {
			fence = m[2]
		}
	}
	return lines
}

// fenceOpen is the parts of line if it opens a fenced code block (indent,
// fence, language), else nil. After a backtick fence no backtick may
// follow on the line (```js``` is inline code, as in CommonMark).
func fenceOpen(line string) []string {
	m := reFenceAny.FindStringSubmatch(line)
	if m == nil || (m[2][0] == '`' && strings.Contains(line[len(m[0]):], "`")) {
		return nil
	}
	return m
}

func blank(s string) bool { return strings.TrimSpace(s) == "" }

func indentOf(s string) int { return len(s) - len(strings.TrimLeft(s, " ")) }

// maxDepth is how deep quotes, lists and inline marks nest before what is
// deeper is shown as plain text: a file of a million ">" must not use up
// the stack of the one server every board shares.
const maxDepth = 32

// linkMax is how far a link's ] and ) are looked for, so that a file of
// many [ takes no more than linear time.
const linkMax = 512

// renderBlocks renders lines as blocks, depth deep in quotes and lists;
// tight leaves a paragraph without <p> (an item of a tight list).
func renderBlocks(b *mdOut, lines []string, tight bool, depth int) {
	if depth > maxDepth {
		b.WriteString("<p>" + html.EscapeString(strings.Join(lines, "\n")) + "</p>\n")
		return
	}
	walkBlocks(b, findFolds(lines, depth), tight, depth)
}

// walkBlocks reads the blocks of f's lines and renders them. When b is nil
// it only reads them, to find f's folds: so a fold's tags are told from the
// text of a code block, a quote or a list by the same reading that renders.
func walkBlocks(b *mdOut, f *folds, tight bool, depth int) {
	lines := f.lines
	for i := 0; i < len(lines); {
		if next, ok := f.tag(b, i); ok {
			i = next
			continue
		}
		line := lines[i]
		switch {
		case blank(line):
			i++
		case fenceOpen(line) != nil:
			m := fenceOpen(line)
			fence, lang := m[2], m[3]
			i++
			var code []string
			for i < len(lines) {
				t := strings.TrimLeft(lines[i], " ")
				if strings.HasPrefix(t, fence[:3]) && strings.Trim(t, fence[:1]+" ") == "" && len(strings.TrimRight(t, " ")) >= len(fence) {
					i++
					break
				}
				code = append(code, strings.TrimPrefix(lines[i], m[1]))
				i++
			}
			if b == nil {
				break
			}
			if strings.EqualFold(lang, "mermaid") {
				// Drawn by Mermaid in the page; the text, escaped, is what it reads.
				b.WriteString(`<pre class="mermaid">` + html.EscapeString(strings.Join(code, "\n")) + "</pre>\n")
				break
			}
			b.WriteString("<pre><code")
			if lang != "" {
				b.WriteString(` class="language-` + html.EscapeString(lang) + `"`)
			}
			b.WriteString(">")
			b.WriteString(highlight(lang, strings.Join(code, "\n")))
			if len(code) > 0 {
				b.WriteString("\n")
			}
			b.WriteString("</code></pre>\n")
		case reHeading.MatchString(line):
			i++
			if b == nil {
				break
			}
			m := reHeading.FindStringSubmatch(line)
			n := string(rune('0' + len(m[1])))
			if b.title == "" && len(m[1]) <= 2 {
				b.title = strings.TrimSpace(plainText(m[2]))
			}
			id := html.EscapeString(b.slug(plainText(m[2])))
			b.WriteString("<h" + n + ` id="` + id + `"><a class="anchor" href="#` + id + `" aria-label="この見出しへのリンク">#</a>` + inline(m[2]) + "</h" + n + ">\n")
		case reRule.MatchString(line):
			i++
			if b != nil {
				b.WriteString("<hr>\n")
			}
		case strings.HasPrefix(strings.TrimLeft(line, " "), ">") && indentOf(line) < 4:
			var q []string
			for i < len(lines) && !blank(lines[i]) {
				t := strings.TrimLeft(lines[i], " ")
				if len(q) > 0 && f.at(i) {
					break
				}
				if strings.HasPrefix(t, ">") {
					t = strings.TrimPrefix(strings.TrimPrefix(t, ">"), " ")
				}
				q = append(q, t)
				i++
			}
			if b == nil {
				break
			}
			if m := reAlert.FindStringSubmatch(q[0]); m != nil && alertKinds[strings.ToUpper(m[1])] != "" {
				kind := strings.ToUpper(m[1])
				b.WriteString(`<div class="alert alert-` + strings.ToLower(kind) + `"><p class="alert-title">` + alertKinds[kind] + "</p>\n")
				renderBlocks(b, q[1:], false, depth+1)
				b.WriteString("</div>\n")
				break
			}
			b.WriteString("<blockquote>\n")
			renderBlocks(b, q, false, depth+1)
			b.WriteString("</blockquote>\n")
		case reItem.MatchString(line) && indentOf(line) < 4:
			i = renderList(b, f, i, depth)
		case i+1 < len(lines) && strings.Contains(line, "|") && reTableSep.MatchString(lines[i+1]) && strings.Contains(lines[i+1], "-"):
			i = renderTable(b, lines, i)
		case indentOf(line) >= 4:
			var code []string
			for i < len(lines) && (indentOf(lines[i]) >= 4 || blank(lines[i])) {
				code = append(code, strings.TrimPrefix(lines[i], "    "))
				i++
			}
			if b == nil {
				break
			}
			for len(code) > 0 && blank(code[len(code)-1]) {
				code = code[:len(code)-1]
			}
			b.WriteString("<pre><code>" + html.EscapeString(strings.Join(code, "\n")) + "\n</code></pre>\n")
		default:
			var p []string
			for i < len(lines) && !blank(lines[i]) {
				if len(p) > 0 && (startsBlock(lines[i]) || f.at(i)) {
					break
				}
				if text, ok := f.cutAtClose(i); ok {
					p = append(p, text)
					break
				}
				p = append(p, lines[i])
				i++
			}
			if b == nil {
				break
			}
			text := inline(strings.Join(trimEach(p), "\n"))
			if tight && len(f.open) == 0 {
				b.WriteString(text + "\n")
			} else {
				b.WriteString("<p>" + text + "</p>\n")
			}
		}
	}
}

// startsBlock says whether line ends a paragraph above it.
func startsBlock(line string) bool {
	if indentOf(line) >= 4 {
		return false
	}
	return fenceOpen(line) != nil || reHeading.MatchString(line) || reRule.MatchString(line) ||
		strings.HasPrefix(strings.TrimLeft(line, " "), ">") || reItem.MatchString(line)
}

func trimEach(ls []string) []string {
	out := make([]string, len(ls))
	for i, l := range ls {
		out[i] = strings.TrimLeft(l, " ")
	}
	return out
}

// renderList renders the list starting at line i of f, and says where it
// ends (b nil: only that).
func renderList(b *mdOut, f *folds, i, depth int) int {
	lines := f.lines
	m := reItem.FindStringSubmatch(lines[i])
	base := len(m[1])
	mark := m[2]
	ordered := m[2][0] >= '0' && m[2][0] <= '9'
	type item struct {
		lines []string
	}
	var items []item
	loose := false
	for i < len(lines) {
		line := lines[i]
		mm := reItem.FindStringSubmatch(line)
		if mm == nil || len(mm[1]) != base || (mm[2][0] >= '0' && mm[2][0] <= '9') != ordered {
			break
		}
		content := len(mm[0])
		if mm[3] == "" || len(mm[3]) > 4 {
			content = len(mm[1]) + len(mm[2]) + 1
		}
		first := ""
		if len(line) > content {
			first = line[content:]
		}
		it := item{lines: []string{first}}
		i++
		for i < len(lines) {
			l := lines[i]
			if blank(l) {
				// A blank line goes on only into what is indented after it.
				j := i
				for j < len(lines) && blank(lines[j]) {
					j++
				}
				if j < len(lines) && indentOf(lines[j]) >= content {
					for ; i < j; i++ {
						it.lines = append(it.lines, "")
					}
					loose = true
					continue
				}
				break
			}
			if indentOf(l) >= content {
				it.lines = append(it.lines, l[content:])
			} else if reItem.MatchString(l) || startsBlock(l) || f.at(i) {
				break
			} else {
				it.lines = append(it.lines, strings.TrimLeft(l, " ")) // a lazy line of its paragraph
			}
			i++
		}
		items = append(items, it)
		// A blank line between two items makes the list loose.
		if i < len(lines) && blank(lines[i]) {
			j := i
			for j < len(lines) && blank(lines[j]) {
				j++
			}
			if j < len(lines) {
				if mm := reItem.FindStringSubmatch(lines[j]); mm != nil && len(mm[1]) == base {
					loose = true
					i = j
				}
			}
		}
	}
	if b == nil {
		return i
	}
	tag := "ul"
	if ordered {
		tag = "ol"
		if n := strings.TrimRight(mark, ".)"); n != "1" {
			b.WriteString(`<ol start="` + html.EscapeString(strings.TrimLeft(n, "0")) + `">` + "\n")
		} else {
			b.WriteString("<ol>\n")
		}
	} else {
		b.WriteString("<ul>\n")
	}
	for _, it := range items {
		ls := it.lines
		task := ""
		if tm := reTask.FindStringSubmatch(ls[0] + " "); tm != nil && len(ls[0]) >= 3 {
			checked := ""
			if tm[1] != " " {
				checked = " checked"
			}
			task = `<input type="checkbox" disabled` + checked + `> `
			ls = append([]string{strings.TrimPrefix(ls[0][3:], " ")}, ls[1:]...)
		}
		if task != "" {
			b.WriteString(`<li class="task">` + task)
		} else {
			b.WriteString("<li>")
		}
		renderBlocks(b, ls, !loose, depth+1)
		b.WriteString("</li>\n")
	}
	b.WriteString("</" + tag + ">\n")
	return i
}

func splitRow(line string) []string {
	t := strings.TrimSpace(line)
	t = strings.TrimPrefix(t, "|")
	if strings.HasSuffix(t, "|") && !strings.HasSuffix(t, `\|`) {
		t = t[:len(t)-1]
	}
	var cells []string
	var cur strings.Builder
	code := false
	for k := 0; k < len(t); k++ {
		c := t[k]
		switch {
		case c == '\\' && k+1 < len(t) && t[k+1] == '|':
			cur.WriteByte('|')
			k++
		case c == '`':
			code = !code
			cur.WriteByte(c)
		case c == '|' && !code:
			cells = append(cells, strings.TrimSpace(cur.String()))
			cur.Reset()
		default:
			cur.WriteByte(c)
		}
	}
	return append(cells, strings.TrimSpace(cur.String()))
}

func renderTable(b *mdOut, lines []string, i int) int {
	if b == nil {
		for i += 2; i < len(lines) && !blank(lines[i]) && strings.Contains(lines[i], "|"); i++ {
		}
		return i
	}
	head := splitRow(lines[i])
	var align []string
	for _, c := range splitRow(lines[i+1]) {
		l, r := strings.HasPrefix(c, ":"), strings.HasSuffix(c, ":")
		switch {
		case l && r:
			align = append(align, "center")
		case r:
			align = append(align, "right")
		case l:
			align = append(align, "left")
		default:
			align = append(align, "")
		}
	}
	cell := func(tag string, k int, text string) {
		b.WriteString("<" + tag)
		if k < len(align) && align[k] != "" {
			b.WriteString(` style="text-align:` + align[k] + `"`)
		}
		b.WriteString(">" + inline(text) + "</" + tag + ">")
	}
	b.WriteString("<table>\n<thead><tr>")
	for k, c := range head {
		cell("th", k, c)
	}
	b.WriteString("</tr></thead>\n<tbody>\n")
	i += 2
	for i < len(lines) && !blank(lines[i]) && strings.Contains(lines[i], "|") {
		b.WriteString("<tr>")
		row := splitRow(lines[i])
		for k := range head {
			c := ""
			if k < len(row) {
				c = row[k]
			}
			cell("td", k, c)
		}
		b.WriteString("</tr>\n")
		i++
	}
	b.WriteString("</tbody></table>\n")
	return i
}

// safeURL is u if it may be followed (http, https, mailto, or relative),
// else "". pic also lets a data: picture through.
func safeURL(u string, pic bool) string {
	u = strings.TrimSpace(u)
	if strings.HasPrefix(u, "<") && strings.HasSuffix(u, ">") {
		u = u[1 : len(u)-1]
	}
	lower := strings.ToLower(u)
	scheme, _, hasColon := strings.Cut(lower, ":")
	if hasColon && !strings.ContainsAny(scheme, "/?#") {
		switch {
		case scheme == "http" || scheme == "https" || scheme == "mailto":
		case pic && strings.HasPrefix(lower, "data:image/") && !strings.HasPrefix(lower, "data:image/svg"):
		default:
			return ""
		}
	}
	return u
}

var reBareURL = regexp.MustCompile(`^https?://[^\s<>"]*[^\s<>".,;:!?)\]'*_~]`)

// inline renders the inline Markdown of s, escaping everything else.
func inline(s string) string { return inlineAt(s, 0) }

// inlineAt is inline, depth deep in marks.
func inlineAt(s string, depth int) string {
	if depth > maxDepth {
		return html.EscapeString(s)
	}
	// failed is the marks no closing mark was found for: one found for
	// none from here is found for none further on either, so each is
	// looked for to the end once (linear, not quadratic, in many marks).
	failed := map[string]bool{}
	noTicks := map[int]bool{} // backtick runs no closing run was found for
	var b strings.Builder
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == '\\' && i+1 < len(s) && s[i+1] == '\n':
			b.WriteString("<br>\n")
			i += 2
			continue
		case c == '\\' && i+1 < len(s) && strings.IndexByte("\\`*_{}[]()#+-.!|~<>\"'", s[i+1]) >= 0:
			b.WriteString(html.EscapeString(s[i+1 : i+2]))
			i += 2
			continue
		case c == ' ' && strings.HasPrefix(s[i:], "  \n"):
			b.WriteString("<br>\n")
			i += 3
			continue
		case c == '`':
			n := 0
			for i+n < len(s) && s[i+n] == '`' {
				n++
			}
			ticks := s[i : i+n]
			end := -1
			if !noTicks[n] {
				// None found for a run of n means none further on either:
				// each length is looked for to the end once.
				if end = strings.Index(s[i+n:], ticks); end < 0 {
					noTicks[n] = true
				}
			}
			if end >= 0 {
				code := s[i+n : i+n+end]
				if len(code) > 2 && code[0] == ' ' && code[len(code)-1] == ' ' {
					code = code[1 : len(code)-1]
				}
				b.WriteString("<code>" + html.EscapeString(strings.ReplaceAll(code, "\n", " ")) + "</code>")
				i += n + end + n
				continue
			}
			b.WriteString(ticks)
			i += n
			continue
		case c == '!' && i+1 < len(s) && s[i+1] == '[':
			if text, u, n, ok := linkAt(s[i+1:]); ok {
				if su := safeURL(u, true); su != "" {
					b.WriteString(`<img src="` + html.EscapeString(su) + `" alt="` + html.EscapeString(text) + `">`)
				} else {
					b.WriteString(html.EscapeString(text))
				}
				i += 1 + n
				continue
			}
		case c == '[':
			if text, u, n, ok := linkAt(s[i:]); ok {
				if su := safeURL(u, false); su != "" {
					b.WriteString(`<a href="` + html.EscapeString(su) + `">` + inlineAt(text, depth+1) + `</a>`)
				} else {
					b.WriteString(inlineAt(text, depth+1))
				}
				i += n
				continue
			}
		case c == '<':
			// An autolink is short: > is looked for within linkMax only,
			// so that many < take linear time.
			if end := strings.IndexByte(s[i:min(len(s), i+linkMax)], '>'); end > 0 {
				u := s[i+1 : i+end]
				if !strings.ContainsAny(u, " \n<") && (strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://")) {
					b.WriteString(`<a href="` + html.EscapeString(u) + `">` + html.EscapeString(u) + `</a>`)
					i += end + 1
					continue
				}
			}
		case c == 'h' && (i == 0 || !isWord(s[i-1])):
			if u := reBareURL.FindString(s[i:]); u != "" {
				b.WriteString(`<a href="` + html.EscapeString(u) + `">` + html.EscapeString(u) + `</a>`)
				i += len(u)
				continue
			}
		case c == '*' || c == '_' || c == '~':
			if out, n, ok := emphasis(s[i:], i == 0 || !isWord(s[i-1]), depth, failed); ok {
				b.WriteString(out)
				i += n
				continue
			}
		}
		b.WriteString(html.EscapeString(s[i : i+1]))
		i++
	}
	return b.String()
}

func isWord(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// linkAt reads [text](url "title") at the start of s: its text, url, and
// length.
func linkAt(s string) (text, u string, n int, ok bool) {
	if len(s) > linkMax {
		s = s[:linkMax]
	}
	depth := 0
	end := -1
	for k := 0; k < len(s); k++ {
		switch s[k] {
		case '\\':
			k++
		case '[':
			depth++
		case ']':
			depth--
			if depth == 0 {
				end = k
			}
		}
		if end >= 0 {
			break
		}
	}
	if end < 0 || end+1 >= len(s) || s[end+1] != '(' {
		return "", "", 0, false
	}
	depth = 0
	for k := end + 1; k < len(s); k++ {
		switch s[k] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				target := strings.TrimSpace(s[end+2 : k])
				// A title after the address is dropped.
				if sp := strings.IndexAny(target, " \n"); sp >= 0 {
					target = target[:sp]
				}
				return s[1:end], target, k + 1, true
			}
		case '\n':
			return "", "", 0, false
		}
	}
	return "", "", 0, false
}

// emphasis reads **x**, __x__, *x*, _x_ or ~~x~~ at the start of s.
// A mark in failed is not looked for; one not found is added to it.
func emphasis(s string, wordStart bool, depth int, failed map[string]bool) (string, int, bool) {
	for _, d := range []struct{ mark, tag string }{{"**", "strong"}, {"__", "strong"}, {"~~", "del"}, {"*", "em"}, {"_", "em"}} {
		if !strings.HasPrefix(s, d.mark) || failed[d.mark] {
			continue
		}
		if d.mark[0] == '_' && !wordStart {
			return "", 0, false
		}
		rest := s[len(d.mark):]
		if rest == "" || rest[0] == ' ' || rest[0] == '\n' {
			continue
		}
		for k := 1; k < len(rest); k++ {
			if !strings.HasPrefix(rest[k:], d.mark) || rest[k-1] == ' ' || rest[k-1] == '\\' {
				continue
			}
			// A single mark is not the half of a double one.
			if len(d.mark) == 1 && k+1 < len(rest) && rest[k+1] == d.mark[0] {
				k++
				continue
			}
			if d.mark[0] == '_' && k+len(d.mark) < len(rest) && isWord(rest[k+len(d.mark)]) {
				continue
			}
			return "<" + d.tag + ">" + inlineAt(rest[:k], depth+1) + "</" + d.tag + ">", len(d.mark) + k + len(d.mark), true
		}
		failed[d.mark] = true
	}
	return "", 0, false
}
