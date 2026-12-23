package web

import (
	"html"
	"regexp"
	"slices"
	"strings"

	"github.com/qawatake/pitboard/internal/page"
)

// The colors of a code block in a board's Markdown file. A shell block is
// colored by the board's own lexer (page.CodeLines), as on the board; a
// block of another language by a small lexer of our own that knows only
// strings, comments, numbers and keywords (no dependency, and no script in
// the page). A language it does not know stays plain.

// codeLang is what the small lexer knows of a language.
type codeLang struct {
	line     []string // line comments
	block    [2]string
	quotes   string // string quotes
	keywords map[string]bool
	builtins map[string]bool // types, constants
	// keys colors a key as a keyword: "yaml" (key: at a line's start),
	// "toml" (key = and [table]), "json" (a string before :).
	keys string
}

func wordsOf(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

var cLike = codeLang{line: []string{"//"}, block: [2]string{"/*", "*/"}, quotes: "\"'`"}

var codeLangs = map[string]codeLang{}

func init() {
	add := func(names string, l codeLang, kw, bi string) {
		l.keywords, l.builtins = wordsOf(kw), wordsOf(bi)
		for _, n := range strings.Fields(names) {
			codeLangs[n] = l
		}
	}
	add("go golang", cLike,
		"break case chan const continue default defer else fallthrough for func go goto if import interface map package range return select struct switch type var",
		"bool byte error float32 float64 int int8 int16 int32 int64 rune string uint uint8 uint16 uint32 uint64 uintptr any true false nil iota append cap close copy delete len make new panic print println recover min max clear")
	add("js javascript jsx ts typescript tsx mjs cjs", cLike,
		"async await break case catch class const continue debugger default delete do else export extends finally for from function if import in instanceof let new of return static super switch this throw try typeof var void while with yield as type interface enum implements declare readonly keyof",
		"true false null undefined NaN Infinity string number boolean any unknown never void object console Promise Array Object Map Set JSON Math")
	add("rust rs", codeLang{line: []string{"//"}, block: [2]string{"/*", "*/"}, quotes: "\""},
		"as async await break const continue crate dyn else enum extern fn for if impl in let loop match mod move mut pub ref return self Self static struct super trait type unsafe use where while",
		"true false Some None Ok Err String Vec Option Result Box bool char str i8 i16 i32 i64 i128 isize u8 u16 u32 u64 u128 usize f32 f64")
	add("java kotlin kt swift c cpp c++ h hpp cs csharp scala", cLike,
		"abstract break case catch class const continue default do else enum extends final finally for fun func guard if implements import in interface let namespace new override package private protected public return static struct super switch this throw throws try typedef using val var void volatile when while",
		"true false null nil int long short char float double bool boolean byte String self")
	add("python py", codeLang{line: []string{"#"}, quotes: "\"'"},
		"and as assert async await break class continue def del elif else except finally for from global if import in is lambda nonlocal not or pass raise return try while with yield match case",
		"True False None self int str float bool list dict set tuple print len range open super")
	add("ruby rb", codeLang{line: []string{"#"}, quotes: "\"'"},
		"alias and begin break case class def defined? do else elsif end ensure for if in module next not or redo rescue retry return self super then undef unless until when while yield require",
		"true false nil puts")
	add("sql", codeLang{line: []string{"--"}, block: [2]string{"/*", "*/"}, quotes: "'\""},
		"select from where and or not insert into values update set delete create table drop alter join left right inner outer on group by order having limit offset as distinct union all case when then else end is null in like between primary key references index SELECT FROM WHERE AND OR NOT INSERT INTO VALUES UPDATE SET DELETE CREATE TABLE DROP ALTER JOIN LEFT RIGHT INNER OUTER ON GROUP BY ORDER HAVING LIMIT OFFSET AS DISTINCT UNION ALL CASE WHEN THEN ELSE END IS NULL IN LIKE BETWEEN PRIMARY KEY REFERENCES INDEX",
		"count sum avg min max COUNT SUM AVG MIN MAX true false TRUE FALSE integer text varchar INTEGER TEXT VARCHAR")
	add("json jsonc json5", codeLang{line: []string{"//"}, quotes: "\"", keys: "json"}, "", "true false null")
	add("yaml yml", codeLang{line: []string{"#"}, quotes: "\"'", keys: "yaml"}, "", "true false null yes no on off")
	add("toml ini", codeLang{line: []string{"#", ";"}, quotes: "\"'", keys: "toml"}, "", "true false")
	add("lua", codeLang{line: []string{"--"}, quotes: "\"'"},
		"and break do else elseif end for function goto if in local not or repeat return then until while", "true false nil self")
	add("make makefile dockerfile", codeLang{line: []string{"#"}, quotes: "\"'"},
		"FROM RUN CMD COPY ADD ENV ARG WORKDIR EXPOSE ENTRYPOINT USER VOLUME LABEL ifeq ifneq else endif include define endef", "")
}

// span writes text in color c ("" the normal color).
func span(b *strings.Builder, c, text string) {
	if text == "" {
		return
	}
	if c == "" {
		b.WriteString(html.EscapeString(text))
		return
	}
	b.WriteString(`<span class="c-` + c + `">` + html.EscapeString(text) + `</span>`)
}

// highlight is code (lines joined by \n) as HTML, colored for lang.
func highlight(lang, code string) string {
	lang = strings.ToLower(lang)
	var b strings.Builder
	switch {
	case lang == "diff" || lang == "patch":
		for i, l := range strings.Split(code, "\n") {
			if i > 0 {
				b.WriteByte('\n')
			}
			c := ""
			switch {
			case strings.HasPrefix(l, "+++") || strings.HasPrefix(l, "---") || strings.HasPrefix(l, "@@"):
				c = "meta"
			case strings.HasPrefix(l, "+"):
				c = "add"
			case strings.HasPrefix(l, "-"):
				c = "del"
			}
			span(&b, c, l)
		}
		return b.String()
	case slices.Contains(page.ShellLangs, lang):
		lines := page.CodeLines(lang, strings.Split(code, "\n"))
		if lines == nil { // nothing in the block has a color
			return html.EscapeString(code)
		}
		for i, l := range lines {
			if i > 0 {
				b.WriteByte('\n')
			}
			for _, s := range l {
				span(&b, s.Color, s.Text)
			}
		}
		return b.String()
	}
	l, ok := codeLangs[lang]
	if !ok {
		return html.EscapeString(code)
	}
	if l.keys == "yaml" || l.keys == "toml" {
		re := reYAMLKey
		if l.keys == "toml" {
			re = reTOMLKey
		}
		for i, line := range strings.Split(code, "\n") {
			if i > 0 {
				b.WriteByte('\n')
			}
			if m := re.FindStringSubmatchIndex(line); m != nil {
				span(&b, "", line[:m[2]])
				span(&b, "keyword", line[m[2]:m[3]])
				line = line[m[3]:]
			}
			lexCode(&b, l, line)
		}
		return b.String()
	}
	lexCode(&b, l, code)
	return b.String()
}

var (
	// a YAML key: at a line's start (or after "- "), before ": " or ":" at the end.
	reYAMLKey = regexp.MustCompile(`^\s*(?:-\s+)?([^\s#'"\-{\[][^:#]*?|"[^"]*"|'[^']*')\s*:(?:\s|$)`)
	// a TOML key (before =) or [table].
	reTOMLKey = regexp.MustCompile(`^\s*(\[\[?[^\]]+\]\]?|[A-Za-z0-9_.\-"]+)\s*(?:=|$)`)
)

// lexCode colors code as l: one pass, each piece read once.
func lexCode(b *strings.Builder, l codeLang, s string) {
	plain := 0 // where the uncolored text not yet written starts
	flush := func(i int) { span(b, "", s[plain:i]) }
	for i := 0; i < len(s); {
		c := s[i]
		end, color := 0, ""
		switch {
		case l.block[0] != "" && strings.HasPrefix(s[i:], l.block[0]):
			end = len(s)
			if k := strings.Index(s[i+len(l.block[0]):], l.block[1]); k >= 0 {
				end = i + len(l.block[0]) + k + len(l.block[1])
			}
			color = "comment"
		case startsAny(s[i:], l.line):
			end = len(s)
			if k := strings.IndexByte(s[i:], '\n'); k >= 0 {
				end = i + k
			}
			color = "comment"
		case strings.IndexByte(l.quotes, c) >= 0:
			end = len(s)
			for k := i + 1; k < len(s); k++ {
				if s[k] == '\\' {
					k++
					continue
				}
				if s[k] == c || (s[k] == '\n' && c != '`') {
					end = k + 1
					break
				}
			}
			end = min(end, len(s))
			color = "string"
			if l.keys == "json" && strings.HasPrefix(strings.TrimLeft(s[end:], " \t"), ":") {
				color = "keyword"
			}
		case c >= '0' && c <= '9' && (i == 0 || !isWord(s[i-1])):
			end = i + 1
			for end < len(s) && (isWord(s[end]) || s[end] == '.') {
				end++
			}
			color = "number"
		case isWord(c) && (i == 0 || !isWord(s[i-1])):
			end = i + 1
			for end < len(s) && (isWord(s[end]) || s[end] == '?' && l.keywords["defined?"]) {
				end++
			}
			w := s[i:end]
			switch {
			case l.keywords[w]:
				color = "keyword"
			case l.builtins[w]:
				color = "builtin"
			default:
				i = end
				continue
			}
		default:
			i++
			continue
		}
		flush(i)
		span(b, color, s[i:end])
		i, plain = end, end
	}
	flush(len(s))
}

func startsAny(s string, ps []string) bool {
	for _, p := range ps {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}
