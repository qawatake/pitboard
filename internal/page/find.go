package page

import (
	"strings"
	"unicode"

	"github.com/qawatake/pitboard/internal/board"
	"github.com/qawatake/pitboard/internal/report"
)

// Searching the comments (/ on the comments screen): the words typed,
// split at spaces, must each be found in a comment's text, the title of
// the line it was written on (now, and when written), or what the AI
// wrote on it. Case, and full-width against ASCII letters and symbols
// (U+FF01..FF5E, as the keys are read), do not matter. Not its number,
// no patterns. Both screens go through these: the browser is told what
// was found (Found), never the rule.

const (
	WordFind   = "探す" // the key that opens the search
	WordUnfind = "解除" // esc while the list is narrowed: show every comment again
	// MsgNoFound is what the list says when no comment has the words.
	MsgNoFound = "当たるコメントはありません (esc で解除)"
)

// FindHint is the key that opens the search, on the comments screen (shown
// when there are two comments or more).
func FindHint() Hint { return Hint{"find", "/", WordFind} }

// UpHint is [, after the cursor's line's own keys when that line is one
// level inside another (a screen knows: it is the lines it shows); the
// first to go on a narrow line.
func UpHint() Hint { return Hint{"up", "[", "上へ"} }

// FoundHints is what heads the keys while the list is narrowed to q, kept
// to the end on a narrow line: the words (/ opens the search again with
// them), and esc to show every comment again.
func FoundHints(q string) []Hint {
	return []Hint{{"found", "/", strings.Join(strings.Fields(q), " ")}, {"unfind", "esc", WordUnfind}}
}

// fold is r as the search compares it: lower case, full-width ASCII as
// ASCII. One rune for one, so a place in the folded text is the same
// place in the text.
func fold(r rune) rune {
	if r >= 0xff01 && r <= 0xff5e {
		r -= 0xfee0
	}
	return unicode.ToLower(r)
}

func folded(s string) []rune {
	rs := []rune(s)
	for i, r := range rs {
		rs[i] = fold(r)
	}
	return rs
}

// terms is the words of q, folded.
func terms(q string) [][]rune {
	var out [][]rune
	for _, f := range strings.Fields(q) {
		out = append(out, folded(f))
	}
	return out
}

// Searching says whether q has a word to look for (a query of spaces
// alone shows every comment).
func Searching(q string) bool { return strings.TrimSpace(q) != "" }

func indexRunes(s, sub []rune, from int) int {
	for i := from; i+len(sub) <= len(s); i++ {
		ok := true
		for j := range sub {
			if s[i+j] != sub[j] {
				ok = false
				break
			}
		}
		if ok {
			return i
		}
	}
	return -1
}

func hasTerm(s string, t []rune) bool { return indexRunes(folded(s), t, 0) >= 0 }

// Hits is where the words of q are in s: ranges of runes [from, to), in
// order, those that touch or overlap joined into one.
func Hits(s, q string) [][2]int {
	ts := terms(q)
	if len(ts) == 0 {
		return nil
	}
	fs := folded(s)
	hit := make([]bool, len(fs))
	for _, t := range ts {
		for i := indexRunes(fs, t, 0); i >= 0; i = indexRunes(fs, t, i+1) {
			for j := i; j < i+len(t); j++ {
				hit[j] = true
			}
		}
	}
	var out [][2]int
	for i := 0; i < len(hit); i++ {
		if !hit[i] {
			continue
		}
		j := i
		for j < len(hit) && hit[j] {
			j++
		}
		out = append(out, [2]int{i, j})
		i = j
	}
	return out
}

// titles is the titles of the line comment t was written on: as it is
// now (none when the line is gone), and when written, if that differs.
func (b *Board) titles(t *board.Thought) (now, then string) {
	if t.ID == "" {
		return "", ""
	}
	if n := report.ByID(b.Report.Nodes, t.ID); n != nil {
		now = n.Title()
	}
	if t.Title != "" && t.Title != now {
		then = t.Title
	}
	return now, then
}

// Matches says whether comment t has every word of q (true for a query
// with no word).
func (b *Board) Matches(t *board.Thought, q string) bool {
	now, then := b.titles(t)
	for _, w := range terms(q) {
		if !hasTerm(t.Text, w) && !hasTerm(now, w) && !hasTerm(then, w) && !hasTerm(t.Settled, w) {
			return false
		}
	}
	return true
}

// FoundIn is the comments, in Pending's order, that match q (every one
// for a query with no word).
func (b *Board) FoundIn(q string) []*board.Thought {
	all := b.Pending()
	if !Searching(q) {
		return all
	}
	var out []*board.Thought
	for _, t := range all {
		if b.Matches(t, q) {
			out = append(out, t)
		}
	}
	return out
}

// AboutHits is Hits in About(t), only where it says a title (not in the
// words around them).
func (b *Board) AboutHits(t *board.Thought, q string) [][2]int {
	if t.ID == "" {
		return nil
	}
	now, then := b.titles(t)
	var out [][2]int
	at := 0
	if now != "" {
		out = append(out, Hits(now, q)...)
		at = len([]rune(now))
	} else {
		at = len([]rune(MsgGoneLine))
	}
	if then != "" {
		at += len([]rune(aboutThen))
		for _, h := range Hits(then, q) {
			out = append(out, [2]int{h[0] + at, h[1] + at})
		}
	}
	return out
}

// SettledLine is which line of what the AI wrote on t a list that shows
// one line of it (the first) shows instead while searching for q: the
// first that holds a word found nowhere else it shows (the text, the
// line's title, that first line). 0: the first line.
func (b *Board) SettledLine(t *board.Thought, q string) int {
	lines := strings.Split(strings.TrimSpace(t.Settled), "\n")
	if len(lines) < 2 {
		return 0
	}
	now, then := b.titles(t)
	for _, w := range terms(q) {
		if hasTerm(t.Text, w) || hasTerm(now, w) || hasTerm(then, w) || hasTerm(lines[0], w) {
			continue
		}
		for i, l := range lines[1:] {
			if hasTerm(l, w) {
				return i + 1
			}
		}
	}
	return 0
}

// Seg is a piece of a text as a search shows it: Hit when the words were
// found there.
type Seg struct {
	Text string
	Hit  bool `json:",omitempty"`
}

// Segs is s cut at hits (from Hits).
func Segs(s string, hits [][2]int) []Seg {
	rs := []rune(s)
	var out []Seg
	at := 0
	for _, h := range hits {
		if h[0] > at {
			out = append(out, Seg{Text: string(rs[at:h[0]])})
		}
		out = append(out, Seg{Text: string(rs[h[0]:h[1]]), Hit: true})
		at = h[1]
	}
	if at < len(rs) {
		out = append(out, Seg{Text: string(rs[at:])})
	}
	return out
}

// Found is what a search found, for a screen that is told (the browser):
// the query, the comments that match (their numbers, in Pending's order),
// and where in each the words are.
type Found struct {
	Query string
	N     []int
	Hits  map[int]*FoundHits
}

// FoundHits is a comment's text, the title of its line (as About), and
// what the AI wrote on it, cut where the words were found.
type FoundHits struct {
	Text, About, Settled []Seg
}

// Find is the search for q (nil for a query with no word).
func (b *Board) Find(q string) *Found {
	if !Searching(q) {
		return nil
	}
	f := &Found{Query: q, N: []int{}, Hits: map[int]*FoundHits{}}
	for _, t := range b.FoundIn(q) {
		f.N = append(f.N, t.N)
		// The texts as the page's Comment holds them.
		text := strings.TrimSpace(t.Text)
		f.Hits[t.N] = &FoundHits{
			Text:    Segs(text, Hits(text, q)),
			About:   Segs(b.About(t), b.AboutHits(t, q)),
			Settled: Segs(t.Settled, Hits(t.Settled, q)),
		}
	}
	return f
}

// MatchesLine reports whether all the search words occur on the same
// cursor stop. A code block is one stop, including its continuation lines.
func MatchesLine(n *report.Node, q string) bool {
	s := n.Title()
	if n.Kind == report.KindCode {
		s = strings.Join(n.Code, "\n")
	}
	fs := folded(s)
	for _, w := range terms(q) {
		if indexRunes(fs, w, 0) < 0 {
			return false
		}
	}
	return true
}
