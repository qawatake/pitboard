package report

import (
	"errors"
	"strings"
	"testing"
)

const editBase = `<Title>Ship the CLI</Title>

<Section title="For you">
  <Item id="plan" look="y">The plan
    - first point
  </Item>
</Section>

<Section title="In progress">
  <Item id="impl" state="doing">Implement it</Item>
  <Item id="docs" status="queued">Write the docs
    - the help topic</Item>
</Section>

<Fold id="decided" title="Decided (1)">
  <Item id="r-one" state="done">Rule one</Item>
</Fold>`

func lines(s ...string) string { return strings.Join(s, "\n") }

// mustEdit(t)(SetRow(...)) is the edited report, which must pass check.
func mustEdit(t *testing.T) func(string, error) string {
	return func(got string, err error) string {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		if _, probs, _ := Parse(got); len(probs) > 0 {
			t.Fatalf("the edit left problems %v:\n%s", probs, got)
		}
		return got
	}
}

func section(t *testing.T, src, where string) string {
	t.Helper()
	s, err := RowSource(src, where)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSetAttrs(t *testing.T) {
	got := mustEdit(t)(SetRow(editBase, "impl", Edit{Attrs: []Attr{{"status", `says "hi"`}, {"state", ""}, {"wait", "you"}}}))
	want := `  <Item id="impl" status="says &quot;hi&quot;" wait="you">Implement it</Item>`
	if !strings.Contains(got, "\n"+want+"\n") {
		t.Errorf("got:\n%s", got)
	}
	// Only that line changed.
	if strings.Replace(got, want, `  <Item id="impl" state="doing">Implement it</Item>`, 1) != editBase {
		t.Errorf("other lines changed:\n%s", got)
	}
}

func TestSetTitleMarks(t *testing.T) {
	got := mustEdit(t)(SetRow(editBase, "impl", Edit{Title: "Implement it all", HasTitle: true}))
	if s := section(t, got, "impl"); s != `<Item id="impl" state="doing" look="y">Implement it all</Item>` {
		t.Errorf("one line: %s", s)
	}
	got = mustEdit(t)(SetRow(editBase, "docs", Edit{Title: "Write it", HasTitle: true, Quiet: true}))
	if s := section(t, got, "docs"); s != lines(`<Item id="docs" status="queued">Write it`, `  - the help topic</Item>`) {
		t.Errorf("quiet, contents kept: %s", s)
	}
	got = mustEdit(t)(SetRow(editBase, "decided", Edit{Title: "Settled (1)", HasTitle: true, Quiet: true}))
	if !strings.Contains(got, `<Fold id="decided" title="Settled (1)">`) {
		t.Errorf("fold title:\n%s", got)
	}
}

func TestSetTitleOnNextLine(t *testing.T) {
	src := lines(`<Item id="x">`, `  The title`, `  - a point`, `</Item>`)
	got := mustEdit(t)(SetRow(src, "x", Edit{Title: "New", HasTitle: true, Quiet: true}))
	if got != lines(`<Item id="x">`, `  New`, `  - a point`, `</Item>`) {
		t.Errorf("got:\n%s", got)
	}
}

func TestAddLines(t *testing.T) {
	for _, tc := range []struct {
		name, id string
		quiet    bool
		want     string
	}{
		{"one line item", "impl", false, lines(
			`<Item id="impl" state="doing">Implement it`,
			`  <Look>`,
			`  - parser done`,
			`    - with tests`,
			`  </Look>`,
			`</Item>`)},
		{"closing on its own line", "plan", true, lines(
			`<Item id="plan" look="y">The plan`,
			`  - first point`,
			`  - parser done`,
			`    - with tests`,
			`</Item>`)},
		{"closing after text", "docs", true, lines(
			`<Item id="docs" status="queued">Write the docs`,
			`  - the help topic`,
			`  - parser done`,
			`    - with tests`,
			`</Item>`)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := mustEdit(t)(SetRow(editBase, tc.id, Edit{Add: []string{"- parser done", "  - with tests"}, Quiet: tc.quiet}))
			if s := section(t, got, tc.id); s != tc.want {
				t.Errorf("got:\n%s\nwant:\n%s", s, tc.want)
			}
		})
	}
	if _, err := SetRow(editBase, "decided", Edit{Add: []string{"a line"}}); err != nil {
		t.Errorf("a Fold takes text: %v", err)
	}
}

func TestMoveRecountsFolds(t *testing.T) {
	got := mustEdit(t)(SetRow(editBase, "impl", Edit{Attrs: []Attr{{"state", "done"}}, Place: Place{In: "decided"}}))
	want := lines(
		`<Fold id="decided" title="Decided (2)">`,
		`  <Item id="r-one" state="done">Rule one</Item>`,
		`  <Item id="impl" state="done">Implement it</Item>`,
		`</Fold>`)
	if s := section(t, got, "decided"); s != want {
		t.Errorf("got:\n%s", s)
	}
	if strings.Contains(section(t, got, "In progress"), "impl") {
		t.Error("impl is still in progress")
	}
	// Out again: counted down.
	got = mustEdit(t)(SetRow(got, "r-one", Edit{Place: Place{In: "for you", Top: true}}))
	if !strings.Contains(got, `title="Decided (1)"`) {
		t.Errorf("not counted down:\n%s", got)
	}
	if s := section(t, got, "For you"); !strings.HasPrefix(s, lines(`<Section title="For you">`, `  <Item id="r-one" state="done">Rule one</Item>`, `  <Item id="plan"`)) {
		t.Errorf("--top:\n%s", s)
	}
}

func TestCountLeftAloneWhenItMeansSomethingElse(t *testing.T) {
	src := lines(`<Fold id="f" title="Week (7)">`, `  <Item id="a">A</Item>`, `</Fold>`, `<Item id="b">B</Item>`)
	got := mustEdit(t)(SetRow(src, "b", Edit{Place: Place{In: "f"}}))
	if !strings.Contains(got, `title="Week (7)"`) {
		t.Errorf("got:\n%s", got)
	}
}

func TestMoveBeforeAfterReindents(t *testing.T) {
	got := mustEdit(t)(SetRow(editBase, "plan", Edit{Place: Place{After: "r-one"}}))
	want := lines(
		`<Fold id="decided" title="Decided (2)">`,
		`  <Item id="r-one" state="done">Rule one</Item>`,
		`  <Item id="plan" look="y">The plan`,
		`    - first point`,
		`  </Item>`,
		`</Fold>`)
	if s := section(t, got, "decided"); s != want {
		t.Errorf("got:\n%s", s)
	}
	src := lines(`<Section title="A">`, `  <Item id="x">X`, `    - deep`, `  </Item>`, `</Section>`, `<Item id="top">Top</Item>`)
	got = mustEdit(t)(SetRow(src, "x", Edit{Place: Place{Before: "top"}}))
	if !strings.HasSuffix(got, lines(`<Item id="x">X`, `  - deep`, `</Item>`, `<Item id="top">Top</Item>`)) {
		t.Errorf("dedent:\n%s", got)
	}
}

func TestMoveLeavesNoDoubleBlank(t *testing.T) {
	src := lines(`<Section title="A">`, `  <Item id="a">A</Item>`, ``, `  <Item id="b">B</Item>`, ``, `  <Item id="c">C</Item>`, `</Section>`, `<Section title="B">`, `</Section>`)
	got := mustEdit(t)(SetRow(src, "b", Edit{Place: Place{In: "B"}}))
	want := lines(`<Section title="A">`, `  <Item id="a">A</Item>`, ``, `  <Item id="c">C</Item>`, `</Section>`, `<Section title="B">`, `  <Item id="b">B</Item>`, `</Section>`)
	if got != want {
		t.Errorf("got:\n%s", got)
	}
}

func TestMoveRefusals(t *testing.T) {
	for _, tc := range []struct {
		name string
		id   string
		p    Place
		want string
	}{
		{"no such row", "nope", Place{In: "decided"}, `no row has id "nope"`},
		{"no such section", "impl", Place{In: "later"}, `no Section or Fold "later"`},
		{"ambiguous", "impl", Place{In: "f"}, `matches`},
		{"next to itself", "impl", Place{After: "impl"}, "next to itself"},
		{"into itself", "decided", Place{In: "decided"}, "into itself"},
		{"two places", "impl", Place{In: "decided", After: "plan"}, "one of"},
		{"top without in", "impl", Place{After: "plan", Top: true}, "--top goes with --in"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := editBase + "\n<Fold title=\"Further\">\n  <Item id=\"z\">Z</Item>\n</Fold>"
			_, err := SetRow(src, tc.id, Edit{Place: tc.p})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestNewItemAndAsk(t *testing.T) {
	got := mustEdit(t)(NewItem(editBase, "a-q", "> When?", Edit{Add: []string{"Tomorrow."}, Place: Place{In: "For you"}}))
	want := lines(
		`<Section title="For you">`,
		`  <Item id="plan" look="y">The plan`,
		`    - first point`,
		`  </Item>`,
		`  <Item id="a-q" look="y">> When?`,
		`    Tomorrow.`,
		`  </Item>`,
		`</Section>`)
	if s := section(t, got, "For you"); s != want {
		t.Errorf("got:\n%s", s)
	}
	got = mustEdit(t)(NewItem(editBase, "tests", "Write tests", Edit{Attrs: []Attr{{"status", "queued"}}, Place: Place{Before: "docs"}, Quiet: true}))
	if !strings.Contains(got, "\n  <Item id=\"tests\" status=\"queued\">Write tests</Item>\n  <Item id=\"docs\"") {
		t.Errorf("got:\n%s", got)
	}
	got = mustEdit(t)(NewAsk(editBase, "hook", "Install the hook?", []Attr{{"a", "install it"}, {"b", "look first"}}, Place{In: "for you", Top: true}))
	want = lines(
		`<Section title="For you">`,
		`  <Ask id="hook">Install the hook?`,
		`    <Option key="a">install it</Option>`,
		`    <Option key="b">look first</Option>`,
		`  </Ask>`,
		`  <Item id="plan" look="y">The plan`)
	if s := section(t, got, "For you"); !strings.HasPrefix(s, want) {
		t.Errorf("got:\n%s", s)
	}
	if _, err := NewItem(editBase, "impl", "Again", Edit{Place: Place{In: "decided"}}); err == nil || !strings.Contains(err.Error(), "taken") {
		t.Errorf("taken id: %v", err)
	}
	if _, err := NewItem(editBase, "x", "X", Edit{}); err == nil || !strings.Contains(err.Error(), "say where") {
		t.Errorf("no place: %v", err)
	}
}

func TestNewIntoEmptySection(t *testing.T) {
	src := lines(`<Section title="Empty">`, `</Section>`)
	got := mustEdit(t)(NewItem(src, "a", "A", Edit{Place: Place{In: "empty", Top: true}, Quiet: true}))
	if got != lines(`<Section title="Empty">`, `  <Item id="a">A</Item>`, `</Section>`) {
		t.Errorf("got:\n%s", got)
	}
}

func TestRefusesWhatCheckFails(t *testing.T) {
	_, err := SetRow(editBase, "impl", Edit{Attrs: []Attr{{"state", "bogus"}}})
	var ee *EditError
	if !errors.As(err, &ee) || len(ee.Probs) != 1 || !strings.Contains(ee.Probs[0], `state "bogus"`) || !strings.Contains(ee.Probs[0], `> <Item id="impl" state="bogus">`) {
		t.Errorf("err = %v", err)
	}
	_, err = NewAsk(editBase, "q", "One option?", []Attr{{"a", "only"}}, Place{In: "for you"})
	if !errors.As(err, &ee) {
		t.Errorf("an Ask with one option: %v", err)
	}
	// A problem the report had before is no reason to refuse.
	bad := editBase + "\n<Item id=\"w\" wait=\"me\">W</Item>"
	if _, err := SetRow(bad, "impl", Edit{Attrs: []Attr{{"state", "done"}}}); err != nil {
		t.Errorf("old problem: %v", err)
	}
}

func TestRemoveRows(t *testing.T) {
	got := mustEdit(t)(RemoveRows(editBase, []string{"r-one", "docs"}))
	if !strings.Contains(got, `title="Decided (0)"`) || strings.Contains(got, "docs") || strings.Contains(got, "r-one") {
		t.Errorf("got:\n%s", got)
	}
	if _, err := RemoveRows(editBase, []string{"impl", "nope"}); err == nil {
		t.Error("a missing id removes nothing")
	}
}

func TestRowSource(t *testing.T) {
	if s := section(t, editBase, "plan"); s != lines(`<Item id="plan" look="y">The plan`, `  - first point`, `</Item>`) {
		t.Errorf("got:\n%s", s)
	}
	if s := section(t, editBase, "in prog"); !strings.HasPrefix(s, `<Section title="In progress">`) {
		t.Errorf("got:\n%s", s)
	}
	if _, err := RowSource(editBase, "nope"); err == nil || !strings.Contains(err.Error(), `no row has id "nope"`) {
		t.Errorf("err = %v", err)
	}
}

func TestSpanOfCode(t *testing.T) {
	src := lines(`<Item id="x">X`, `  <Code>`, `  </Item>`, `  </Code>`, `</Item>`)
	nodes, probs, _ := Parse(src)
	if len(probs) > 0 {
		t.Fatal(probs)
	}
	if s, e := ByID(nodes, "x").Span(); s != 1 || e != 5 {
		t.Errorf("span %d-%d", s, e)
	}
}

func TestSetStateDropsStatus(t *testing.T) {
	got := mustEdit(t)(SetRow(editBase, "docs", Edit{Attrs: []Attr{{"state", "doing"}}}))
	if !strings.Contains(got, `<Item id="docs" state="doing">Write the docs`) {
		t.Errorf("got:\n%s", got)
	}
	got = mustEdit(t)(SetRow(editBase, "docs", Edit{Attrs: []Attr{{"state", "doing"}, {"status", "blocked"}}}))
	if !strings.Contains(got, `<Item id="docs" status="blocked" state="doing">`) {
		t.Errorf("got:\n%s", got)
	}
}

func TestClearRewritesText(t *testing.T) {
	src := lines(
		`<Section title="Now (12-13)">`,
		`- old one`,
		`- old two`,
		``,
		`  <Item id="a">A</Item>`,
		`  Some words`,
		``,
		`  <Item id="b">B</Item>`,
		`</Section>`,
		``,
		`<Item id="x">X`,
		`  - old`,
		`  <Code>`,
		`  code`,
		`  </Code>`,
		`</Item>`)
	got := mustEdit(t)(SetRow(src, "now", Edit{Title: "Now (12-14)", HasTitle: true, Clear: true, Add: []string{"- new"}, Quiet: true}))
	want := lines(
		`<Section title="Now (12-14)">`,
		`  <Item id="a">A</Item>`,
		``,
		`  <Item id="b">B</Item>`,
		`  - new`,
		`</Section>`,
		``,
		`<Item id="x">X`)
	if !strings.HasPrefix(got, want) {
		t.Errorf("section:\n%s", got)
	}
	got = mustEdit(t)(SetRow(src, "x", Edit{Clear: true, Add: []string{"- new"}}))
	if !strings.HasSuffix(got, lines(`<Item id="x">X`, `  <Look>`, `  - new`, `  </Look>`, `</Item>`)) {
		t.Errorf("item:\n%s", got)
	}
	got = mustEdit(t)(SetRow(src, "x", Edit{Clear: true}))
	if !strings.HasSuffix(got, lines(`<Item id="x">X`, `</Item>`)) {
		t.Errorf("item cleared:\n%s", got)
	}
	if _, err := SetRow(src, "now", Edit{Place: Place{After: "x"}}); err == nil {
		t.Error("a Section moved")
	}
}

// Found in review: each of these broke an edit or panicked.
func TestEditEdgeCases(t *testing.T) {
	// A mark across lines ends the row on its last line.
	src := lines(`<Section title="S">`, `</Section>`, `<Item id="x">T`, `  - <warn>a`, `  b</warn></Item>`, `<Item id="y">Y</Item>`)
	if _, probs, _ := Parse(src); len(probs) == 0 {
		// Only when the format reads it; then the span must be whole.
		got := mustEdit(t)(SetRow(src, "x", Edit{Place: Place{In: "S"}}))
		if !strings.HasPrefix(got, lines(`<Section title="S">`, `  <Item id="x">T`, `    - <warn>a`, `    b</warn></Item>`, `</Section>`, `<Item id="y">`)) {
			t.Errorf("mark across lines:\n%s", got)
		}
		mustEdit(t)(SetRow(src, "x", Edit{Add: []string{"- more"}}))
	}
	// A lower-case closing tag is an error, not a panic.
	if _, err := SetRow(lines(`<Item id="a">T`, `  - p`, `</item>`), "a", Edit{Add: []string{"- more"}}); err == nil {
		t.Error("lower-case closing tag: no error")
	}
	// A Notice takes lines without a Look.
	got := mustEdit(t)(SetRow(lines(`<Notice id="n">Paused</Notice>`), "n", Edit{Add: []string{"Deploy is paused"}}))
	if got != lines(`<Notice id="n">Paused`, `  Deploy is paused`, `</Notice>`) {
		t.Errorf("notice:\n%s", got)
	}
	// A title on the closing line is replaced, not kept as text.
	got = mustEdit(t)(SetRow(lines(`<Item id="x">`, `  Old</Item>`), "x", Edit{Title: "New", HasTitle: true, Quiet: true}))
	if got != lines(`<Item id="x">`, `  New</Item>`) {
		t.Errorf("title on the closing line:\n%s", got)
	}
	// No id is no row (not the first Fold without one).
	fold := lines(`<Fold title="F">`, `  <Item id="a">A</Item>`, `</Fold>`)
	if _, err := RemoveRows(fold, []string{""}); err == nil {
		t.Error(`rm "" removed something`)
	}
	if _, err := NewItem(fold, "b", "B", Edit{Place: Place{In: " "}}); err == nil {
		t.Error(`--in "" found a place`)
	}
}
