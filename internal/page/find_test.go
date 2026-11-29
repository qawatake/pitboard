package page

import (
	"fmt"
	"os"
	"reflect"
	"testing"

	"github.com/qawatake/pitboard/internal/board"
)

// findBoard is a board with comments to search: on a line (renamed since),
// on a line gone, on no line, one the AI wrote three lines on.
func findBoard(t *testing.T) (*Board, map[string]int) {
	t.Helper()
	st := board.Open(t.TempDir(), "s1")
	if err := os.MkdirAll(st.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, st, "<Item id=\"hook\">Hook を入れるか決める</Item>\n")
	ns := map[string]int{}
	for _, c := range []struct{ name, id, title, text string }{
		{"renamed", "hook", "フックの件", "Stop でいい？"},
		{"gone", "old", "消えた行", "あとで見る"},
		{"none", "", "", "ＡＱＵＡ はどうしているか\n二行目"},
		{"settled", "", "", "色の話"},
	} {
		e, err := st.Append(board.Event{Op: "thought", ID: c.id, Title: c.title, Text: c.text})
		if err != nil {
			t.Fatal(err)
		}
		ns[c.name] = e.N
	}
	st.Append(board.Event{Op: "send"})
	st.Changes()
	if err := st.SettleAll([]board.Settlement{{N: ns["settled"], State: "done", Text: "決めた\n理由は二つ\nSKILL.md に足した"}}); err != nil {
		t.Fatal(err)
	}
	return Open(st), ns
}

func foundNs(b *Board, q string) []int {
	var out []int
	for _, t := range b.FoundIn(q) {
		out = append(out, t.N)
	}
	return out
}

// What a search finds: every word, anywhere in a comment's text, its
// line's titles (now and when written) and what the AI wrote; case and
// full-width letters do not matter; not the number, not the words around
// the titles.
func TestMatches(t *testing.T) {
	b, ns := findBoard(t)
	all := foundNs(b, "")
	if len(all) != 4 {
		t.Fatalf("no words: %v", all)
	}
	if got := foundNs(b, "   "); !reflect.DeepEqual(got, all) {
		t.Errorf("spaces alone: %v", got)
	}
	for _, c := range []struct {
		q    string
		want []int
	}{
		{"stop", []int{ns["renamed"]}},     // the text, any case
		{"ｓｔｏｐ", []int{ns["renamed"]}},     // full-width
		{"hook", []int{ns["renamed"]}},     // the line's title now
		{"フック", []int{ns["renamed"]}},      // its title when written
		{"消えた", []int{ns["gone"]}},         // a line gone: its title then
		{"報告にもう", nil},                     // not the words around the titles
		{"書いたとき", nil},                     // nor these
		{"aqua", []int{ns["none"]}},        // full-width text, ASCII query
		{"skill.md", []int{ns["settled"]}}, // what the AI wrote, past its first line
		{"色 skill", []int{ns["settled"]}},  // every word (AND)
		{"色 hook", nil},                    // in different comments: none
		{fmt.Sprint(ns["gone"]), nil},      // not the number
		{"二行目", []int{ns["none"]}},         // the text's second line
		{"Stop　でいい", []int{ns["renamed"]}}, // a full-width space splits too
		{"いい？ Hook", []int{ns["renamed"]}}, // text and title together
		{"nothing-like-it", nil},
	} {
		if got := foundNs(b, c.q); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q: %v, want %v", c.q, got, c.want)
		}
	}
}

func TestHits(t *testing.T) {
	for _, c := range []struct {
		s, q string
		want [][2]int
	}{
		{"Hook を入れる", "hook", [][2]int{{0, 4}}},
		{"ａｂｃ abc", "ABC", [][2]int{{0, 3}, {4, 7}}},
		{"abcd", "ab bc", [][2]int{{0, 3}}}, // overlapping: one
		{"abab", "ab", [][2]int{{0, 4}}},    // touching: one
		{"日本語の本", "本", [][2]int{{1, 2}, {4, 5}}},
		{"abc", "", nil},
	} {
		if got := Hits(c.s, c.q); !reflect.DeepEqual(got, c.want) {
			t.Errorf("Hits(%q, %q) = %v, want %v", c.s, c.q, got, c.want)
		}
	}
	if got := Segs("aXbX", [][2]int{{1, 2}, {3, 4}}); !reflect.DeepEqual(got, []Seg{{"a", false}, {"X", true}, {"b", false}, {"X", true}}) {
		t.Errorf("Segs: %v", got)
	}
}

// The hits in About are in the titles only, at their places in it.
func TestAboutHits(t *testing.T) {
	b, ns := findBoard(t)
	renamed, gone := b.Thought(ns["renamed"]), b.Thought(ns["gone"])
	if a := b.About(renamed); a != "Hook を入れるか決める (書いたときは: フックの件)" {
		t.Fatalf("About %q", a)
	}
	if got := Segs(b.About(renamed), b.AboutHits(renamed, "hook フック 書いた")); !reflect.DeepEqual(got, []Seg{
		{"Hook", true}, {" を入れるか決める (書いたときは: ", false}, {"フック", true}, {"の件)", false},
	}) {
		t.Errorf("renamed: %v", got)
	}
	if got := Segs(b.About(gone), b.AboutHits(gone, "消えた 行")); !reflect.DeepEqual(got, []Seg{
		{"(報告にもうない行) (書いたときは: ", false}, {"消えた行", true}, {")", false},
	}) {
		t.Errorf("gone: %v", got)
	}
}

// A list that shows the first line of what the AI wrote shows the line
// with a word found nowhere else it shows.
func TestSettledLine(t *testing.T) {
	b, ns := findBoard(t)
	s := b.Thought(ns["settled"])
	for q, want := range map[string]int{"skill": 3 - 1, "理由": 1, "決めた": 0, "色": 0, "色 理由": 1, "決めた 理由": 1, "": 0} {
		if got := b.SettledLine(s, q); got != want {
			t.Errorf("%q: line %d, want %d", q, got, want)
		}
	}
}

// What the browser is told: the comments found, in order, and their
// texts cut where the words are.
func TestFind(t *testing.T) {
	b, ns := findBoard(t)
	if b.Find("  ") != nil {
		t.Error("no words: something found")
	}
	f := b.Find("見る 消えた")
	if f == nil || !reflect.DeepEqual(f.N, []int{ns["gone"]}) || len(f.Hits) != 1 {
		t.Fatalf("found %+v", f)
	}
	h := f.Hits[ns["gone"]]
	if !reflect.DeepEqual(h.Text, []Seg{{"あとで", false}, {"見る", true}}) || len(h.About) != 3 || len(h.Settled) != 0 {
		t.Errorf("hits %+v", h)
	}
	if f := b.Find("zzz"); f == nil || f.N == nil || len(f.N) != 0 {
		t.Errorf("none found: %+v", f)
	}
	// The keys: / 探す drops first; the words and esc 解除 stay.
	if DropRank(FindHint().Do) != RankLink || DropRank("found") != 0 || DropRank("unfind") != 0 {
		t.Error("ranks")
	}
	if hs := FoundHints(" a  b "); hs[0].Word != "a b" || hs[1].Key != "esc" {
		t.Errorf("FoundHints %v", hs)
	}
}
