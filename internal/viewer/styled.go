package viewer

import (
	"strconv"
	"strings"

	"github.com/qawatake/pitboard/internal/page"
	"github.com/qawatake/pitboard/internal/report"
)

// Styled text: one style per rune, so that wrapping and truncating can work
// on cells without cutting escape sequences.

type cell struct {
	r        rune
	st       string
	link     string // a URL: the cell is part of an OSC 8 hyperlink
	hit      bool   // part of a search match
	key      bool   // inside a single unbreakable key name
	keyStart bool   // first cell of that key
	row      bool   // part of a jump ([text](#id)) or its digit
}

type text []cell

func plainText(s, st string) text {
	var t text
	for _, r := range clean(s) {
		t = append(t, cell{r: r, st: st})
	}
	return t
}

// inline renders inline Markdown (page.Spans): code spans (no backticks,
// the normal color), links (title only) and **bold** (no asterisks).
func inline(s, base string) text {
	var t text
	for _, sp := range page.Spans(s) {
		st := base
		switch sp.Style {
		case page.StyleMark, page.StyleKey:
			t = append(t, markedText(sp, base)...)
			continue
		case page.StyleCode:
			// the normal color: the palette has no meaning for code
		case page.StyleLink:
			st += cStructure
		case page.StyleBold:
			st += bold
		}
		t = append(t, plainText(sp.Text, st)...)
	}
	return t
}

// inline is inline (the free function) on the board: a jump
// ([text](#id)) to a row in the report is drawn as a link (structure,
// underlined), and while g waits on its line, its digit goes right before
// it; one to a row no longer there, or to the line's own row, is plain
// text. A link out that opens
// is drawn as a Door's URL is: underlined, a hyperlink (OSC 8) to its
// URL, its digit before it while g waits; one with no scheme is only
// colored (it is not opened).
func (a *app) inline(s, base string) text { return a.inlineOf(nil, s, base) }

// inlineOf is inline for text s of line n (its text, or the body of its
// head word): while g waits on n's row, each link of s carries n's digit
// for it (page.LinkNums, by line, in order).
func (a *app) inlineOf(n *report.Node, s, base string) text {
	markBase := base
	if n != nil && n.Inner && !n.Head && base == dim {
		markBase = ""
	}
	t := a.inlineWithMarks(n, s, base, markBase)
	if n != nil && a.reportFind != "" && !a.onComments() && page.MatchesLine(n, a.reportFind) {
		return marked(t, 0, page.Hits(t.plain(), a.reportFind))
	}
	return t
}

func (a *app) inlineWithMarks(n *report.Node, s, base, markBase string) text {
	var t text
	nums, k := a.linkNums[n], 0      // the digits of s's links, in order
	letters, ci := a.copySpans[n], 0 // while y waits: the letters of its code spans
	for _, sp := range page.Spans(s) {
		st := base
		switch sp.Style {
		case page.StyleMark, page.StyleKey:
			t = append(t, markedText(sp, markBase)...)
			continue
		case page.StyleCode:
			// the normal color: the palette has no meaning for code
			if ci < len(letters) && letters[ci] != "" {
				t = append(t, copyMark(letters[ci])...)
			}
			ci++
		case page.StyleLink:
			d := 0
			if k < len(nums) {
				d = nums[k]
			}
			k++
			id, row := strings.CutPrefix(sp.URL, "#")
			switch {
			case !row && page.OpensOf(sp.URL) != "":
				st += cStructure + ul
				if n := d; n > 0 {
					t = append(t, plainText(strconv.Itoa(n), base+bold+cStructure).hyperlink(sp.URL)...)
				}
				t = append(t, plainText(sp.Text, st).hyperlink(sp.URL)...)
				continue
			case !row:
				st += cStructure
			case a.b == nil || !a.b.Known(id) || (n != nil && page.LinkRow(n).ID == id):
				// plain: gone, or the line's own row (not counted)
			default:
				st += cStructure + ul
				if n := d; n > 0 {
					t = append(t, rowCells(plainText(strconv.Itoa(n), base+bold+cStructure))...)
				}
				t = append(t, rowCells(plainText(sp.Text, st))...)
				continue
			}
		case page.StyleBold:
			st += bold
		}
		t = append(t, plainText(sp.Text, st)...)
	}
	return t
}

// markedText applies semantic color except where the row supplies its own.
func markedText(sp page.Span, base string) text {
	st := strings.ReplaceAll(base, bold, "")
	heading := strings.Contains(base, cStructure) && strings.Contains(base, bold)
	if !heading && !strings.Contains(base, dim) {
		st += palette[sp.Color]
	}
	if sp.Style == page.StyleKey && !strings.Contains(st, bold) {
		st += bold
	}
	t := plainText(sp.Text, st)
	if sp.Style == page.StyleKey && len(t) > 0 {
		for i := range t {
			t[i].key = true
		}
		t[0].keyStart = true
	}
	return t
}

// rowCells marks t as a jump's (a Door's URL does not cover it).
func rowCells(t text) text {
	for i := range t {
		t[i].row = true
	}
	return t
}

func (t text) width() int {
	w := 0
	for _, c := range t {
		w += runeWidth(c.r)
	}
	return w
}

// hyperlink marks t as a link to url (OSC 8: terminals that support it
// make it clickable; others show the text as it is).
func (t text) hyperlink(url string) text {
	out := make(text, len(t))
	for i, c := range t {
		c.link = url
		out[i] = c
	}
	return out
}

func (t text) String() string {
	var b strings.Builder
	cur, link := "", ""
	for _, c := range t {
		if c.link != link {
			if link != "" {
				b.WriteString("\x1b]8;;\x1b\\")
			}
			if c.link != "" {
				b.WriteString("\x1b]8;;" + safeURL(c.link) + "\x1b\\")
			}
			link = c.link
		}
		if c.st != cur {
			if cur != "" {
				b.WriteString(rst)
			}
			b.WriteString(c.st)
			cur = c.st
		}
		b.WriteRune(printable(c.r))
	}
	if link != "" {
		b.WriteString("\x1b]8;;\x1b\\")
	}
	if cur != "" {
		b.WriteString(rst)
	}
	return b.String()
}

// safeURL keeps only printable ASCII in a URL put into an escape sequence,
// so a URL cannot end the sequence early or inject another.
func safeURL(u string) string {
	var b strings.Builder
	for _, r := range u {
		if r > 0x20 && r < 0x7f {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// trunc cuts t to w cells, ending in … when cut. It looks at each cell
// once, so a very long line costs no more than its length.
func (t text) trunc(w int) text {
	keep, acc := 0, 0 // keep: how many cells fit in w-1 (room for the …)
	for i, c := range t {
		rw := runeWidth(c.r)
		if acc+rw > w {
			st := ""
			if keep > 0 {
				st = t[keep-1].st
			}
			return append(append(text{}, t[:keep]...), cell{r: '…', st: st})
		}
		acc += rw
		if acc <= w-1 {
			keep = i + 1
		}
	}
	return t
}

// capped keeps at most n cells of t, ending in … when cut. Titles go
// through it before they are drawn, so no line costs more than a few
// screens' worth of work however long the AI made it.
func (t text) capped(n int) text {
	if len(t) <= n {
		return t
	}
	return append(append(text{}, t[:n-1]...), cell{r: '…', st: t[n-2].st})
}

// wrap breaks t into lines of at most w cells. ASCII words are kept whole
// when possible; CJK breaks anywhere except before closing punctuation.
func (t text) wrap(w int) []text {
	w = max(w, 4)
	var out []text
	var cur text
	cw := 0
	for i := 0; i < len(t); i++ {
		c := t[i]
		if c.keyStart {
			end := i + 1
			for end < len(t) && t[end].key && !t[end].keyStart {
				end++
			}
			key := t[i:end].trunc(w)
			width := key.width()
			if cw > 0 && cw+width > w {
				for len(cur) > 0 && cur[len(cur)-1].r == ' ' {
					cur = cur[:len(cur)-1]
				}
				out = append(out, cur)
				cur, cw = nil, 0
			}
			cur = append(cur, key...)
			cw += width
			i = end - 1
			continue
		}
		if c.r == '\n' { // a line break the AI asked for
			out = append(out, cur)
			cur, cw = nil, 0
			continue
		}
		rw := runeWidth(c.r)
		if cw+rw > w {
			var carry text
			if c.r != ' ' {
				// back up to the start of an ASCII word
				i := len(cur)
				for i > 0 && !cur[i-1].key && cur[i-1].r < 0x80 && cur[i-1].r != ' ' {
					i--
				}
				if i > 0 && i < len(cur) && c.r < 0x80 {
					carry = append(carry, cur[i:]...)
					cur = cur[:i]
				} else if strings.ContainsRune("、。，．）」』】！？!?,.)", c.r) && len(cur) > 1 && !cur[len(cur)-1].key {
					carry = text{cur[len(cur)-1]}
					cur = cur[:len(cur)-1]
				}
			}
			for len(cur) > 0 && cur[len(cur)-1].r == ' ' {
				cur = cur[:len(cur)-1]
			}
			out = append(out, cur)
			cur, cw = carry, carry.width()
			if c.r == ' ' && len(cur) == 0 {
				continue
			}
		}
		cur = append(cur, c)
		cw += rw
	}
	return append(out, cur)
}

// printable keeps control characters (newlines, tabs, escapes, C1 codes)
// from reaching the terminal: every text drawn goes through String, which
// shows them as a space.
func printable(r rune) rune {
	if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) {
		return ' '
	}
	return r
}

// plain is the text without its styles.
func (t text) plain() string {
	r := make([]rune, len(t))
	for i, c := range t {
		r[i] = c.r
	}
	return string(r)
}
