package viewer

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/qawatake/pitboard/internal/report"
)

// digitCase is a case of testdata/digits/cases.json (its "about" says
// what each field is). The web probe (scripts/web-probe.mjs, digitstable)
// checks the same cases in the browser.
type digitCase struct {
	Rows  string
	At    string
	State string
	Shown []string
	List  []string
	More  int
	Hint  string
	Dest  string
}

func digitCases(t *testing.T) (string, []digitCase) {
	t.Helper()
	src, err := os.ReadFile("testdata/digits/board.md")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("testdata/digits/cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct{ Cases []digitCase }
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	return string(src), doc.Cases
}

// squash is s without white space (a list wraps, a line reflows).
func squash(s string) string {
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == '\n' || r == '\u00a0' || r == '\t' }), "")
}

// lineAt is the line the cursor stops at whose text starts with at and a
// space (or is at).
func lineAt(nodes []*report.Node, at string) *report.Node {
	var found *report.Node
	report.WalkDeep(nodes, func(n *report.Node) {
		s := report.PlainOf(n.Text)
		if n.Kind == report.KindCode {
			s = strings.Join(n.Code, " ")
		}
		if found == nil && n.Key != "" && (s == at || strings.HasPrefix(s, at+" ")) {
			found = n
		}
	})
	return found
}

// The g digits of every line of the board, with every line open, with
// the top-level Folds only, and with none: the digits drawn before the links on screen (and no other), g's
// list, the g N hint and where the line goes (SPEC.md 数字の単位).
func TestDigitsTable(t *testing.T) {
	src, cases := digitCases(t)
	if _, probs, _ := report.Parse(src); len(probs) > 0 {
		t.Fatalf("the board has errors: %+v", probs)
	}
	for _, state := range []string{"closed", "folds", "open"} {
		st := testStore(t)
		os.WriteFile(st.ReportPath(), []byte(src), 0o644)
		a := testApp(t, st)
		a.t.w, a.t.h = 160, 160
		a.render()
		pv := a.top()
		if state != "closed" {
			report.WalkDeep(a.b.Report.Nodes, func(n *report.Node) {
				if n.Key != "" && a.canOpen(pv, n) && (state == "open" || (n.Kind == report.KindDetails && n.Depth == 0)) {
					pv.open[n.Key] = true
				}
			})
			a.render()
		}
		// The report without the hint lines, and without the gutter's
		// first columns (where g puts its letters), squashed.
		body := func() string {
			ls, _ := screen(t, a)
			ls = ls[:len(ls)-4]
			for i, l := range ls {
				if r := []rune(l); len(r) > 2 {
					ls[i] = string(r[2:])
				}
			}
			return squash(strings.Join(ls, "\n"))
		}
		for _, c := range cases {
			if c.State != "both" && c.State != state {
				continue
			}
			name := state + " " + c.At + " (" + c.Rows + ")"
			n := lineAt(a.b.Report.Nodes, c.At)
			if n == nil {
				t.Errorf("%s: no line", name)
				continue
			}
			pv.cur = n.Key
			a.render()
			// The g N hint offered (the hint line leaves it out first
			// when the line is full: SPEC.md 行き先).
			hint := ""
			for _, h := range a.b.Offer(n, pv.touch()).Hints {
				if h.Do == "link" {
					hint = squash(h.Key + h.Word)
				}
			}
			if hint != c.Hint {
				t.Errorf("%s: hint %q, want %q", name, hint, c.Hint)
			}
			dest := strings.TrimPrefix(squash(a.dest(n, false).plain()), "https://")
			if dest != c.Dest {
				t.Errorf("%s: dest %q, want %q", name, dest, c.Dest)
			}
			before := body()
			a.handle(key{r: 'g'})
			after := body()
			list := squash(plainLines(a.bottomLines(0)))
			nums := len(a.jumpLinks)
			a.handle(key{name: "esc"})
			got := after
			for _, d := range c.Shown {
				if k := strings.Count(after, d); k != 1 {
					t.Errorf("%s: %q drawn %d times\n%s", name, d, k, after)
				}
				got = strings.Replace(got, d, d[1:], 1)
			}
			if got != before {
				t.Errorf("%s: digits other than %q:\n%s\nwas\n%s", name, c.Shown, after, before)
			}
			for _, l := range c.List {
				if !strings.Contains(list, l) {
					t.Errorf("%s: g list %q, no %q", name, list, l)
				}
			}
			if nums != len(c.List) {
				t.Errorf("%s: %d digits in the list, want %d: %q", name, nums, len(c.List), list)
			}
			if more := "…+" + strconv.Itoa(c.More); (c.More > 0) != strings.Contains(list, more) {
				t.Errorf("%s: g list %q, want %d without a digit", name, list, c.More)
			}
		}
	}
}
