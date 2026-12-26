package report

import (
	"strings"
	"testing"
)

// One set changes the part it found first, whatever the edit does to the
// title it was found by.
func TestSetKeepsToThePartItFound(t *testing.T) {
	add := []string{"- x"}
	for _, other := range []string{"Now and then", "Later", "Later on", "Else"} {
		for _, part := range []string{"Section", "Fold"} {
			for _, quiet := range []string{"", ` quiet="y"`} {
				rest := lines(
					`<Section title="`+other+`">`,
					`  - keep`,
					`  <Item id="k">K</Item>`,
					`</Section>`)
				src := lines(`<`+part+` title="Now"`+quiet+`>`, `  - old`, ``, `  <Item id="a">A</Item>`, `  - old`, `</`+part+`>`, rest)
				for name, e := range map[string]Edit{
					"quiet kept": {},
					"quiet set":  {Attrs: []Attr{{"quiet", "y"}}},
					"quiet off":  {Attrs: []Attr{{"quiet", ""}}},
				} {
					e.Title, e.HasTitle, e.Clear, e.Add, e.Quiet = "Later", true, true, add, true
					q := quiet
					switch name {
					case "quiet set":
						q = ` quiet="y"`
					case "quiet off":
						q = ""
					}
					want := lines(`<`+part+` title="Later"`+q+`>`, `  <Item id="a">A</Item>`, `  - x`, `</`+part+`>`, rest)
					got, err := SetRow(src, "Now", e)
					if err != nil {
						t.Errorf("%s%s, %s, by %q: %v", part, quiet, name, other, err)
					} else if got != want {
						t.Errorf("%s%s, %s, by %q:\n%s", part, quiet, name, other, got)
					}
				}
			}
		}
	}
}

// --clear leaves the closing tag where --add then puts its lines.
func TestClearThenAdd(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{`<Section title="Now">`, lines(`<Section title="Later">`, `  - x`, `</Section>`)},
		{lines(`<Section title="Now">`, `  - old`), lines(`<Section title="Later">`, `  - x`, `</Section>`)},
		{lines(`<Section title="Now">`, `  - old`, `  - old`, ``, `  - old`), lines(`<Section title="Later">`, `  - x`, `</Section>`)},
	} {
		after := lines(``, `</Section>`, `<Item id="z">Z</Item>`)
		got := mustEdit(t)(SetRow(c.src+after, "Now", Edit{Title: "Later", HasTitle: true, Clear: true, Add: []string{"- x"}, Quiet: true}))
		if want := c.want + "\n" + `<Item id="z">Z</Item>`; got != want {
			t.Errorf("section:\n%s", got)
		}
	}
	for _, src := range []string{
		`<Item id="i">T</Item>`,
		lines(`<Item id="i">T`, `</Item>`),
		lines(`<Item id="i">T`, `  - old`, `  - old</Item>`),
		lines(`<Item id="i">T`, `  - old`, ``, `  - old`, `</Item>`),
	} {
		got := mustEdit(t)(SetRow(lines(src, `<Item id="z">Z</Item>`), "i", Edit{Title: "N", HasTitle: true, Clear: true, Add: []string{"- x"}, Quiet: true}))
		if want := lines(`<Item id="i">N`, `  - x`, `</Item>`, `<Item id="z">Z</Item>`); got != want {
			t.Errorf("item from\n%s\ngot\n%s", src, got)
		}
	}
	// The title on a line of its own.
	got := mustEdit(t)(SetRow(lines(`<Item id="i">`, `  T`, `  - old`, `</Item>`), "i", Edit{Title: "N", HasTitle: true, Clear: true, Add: []string{"- x"}, Quiet: true}))
	if want := lines(`<Item id="i">`, `  N`, `  - x`, `</Item>`); got != want {
		t.Errorf("title on its own line:\n%s", got)
	}
}

// A row with an id keeps to it through a new title, --clear and a move.
func TestRetitleClearAndMove(t *testing.T) {
	src := lines(
		`<Section title="Now">`,
		`  <Fold title="Log" id="f">`,
		`    - old`,
		`  </Fold>`,
		`</Section>`,
		`<Section title="Done">`,
		`</Section>`)
	got := mustEdit(t)(SetRow(src, "f", Edit{Title: "Now", HasTitle: true, Clear: true, Add: []string{"- x"}, Quiet: true, Place: Place{In: "Done"}}))
	want := lines(
		`<Section title="Now">`,
		`</Section>`,
		`<Section title="Done">`,
		`  <Fold title="Now" id="f">`,
		`    - x`,
		`  </Fold>`,
		`</Section>`)
	if got != want {
		t.Errorf("moved:\n%s", got)
	}
	// A Fold found by its title does not move, and neither does a row
	// added to it whose id is that title.
	src = lines(`<Fold title="Now">`, `  - old`, `</Fold>`, `<Section title="Done">`, `</Section>`)
	_, err := SetRow(src, "now", Edit{Add: []string{`<Item id="now">N</Item>`}, Quiet: true, Place: Place{In: "Done"}})
	if err == nil || !strings.Contains(err.Error(), `no row has id "now"`) {
		t.Errorf("moved by title: %v", err)
	}
}

// A new title that ends in a number stays as given, also when another part
// with that title counts its rows; that one is still counted.
func TestRetitleLikeACountedPart(t *testing.T) {
	src := lines(
		`<Section title="Now">`,
		`</Section>`,
		`<Section title="Done (1)">`,
		`  <Item id="a">A</Item>`,
		`</Section>`)
	got := mustEdit(t)(SetRow(src, "Now", Edit{Title: "Done (12)", HasTitle: true}))
	if want := strings.Replace(src, `"Now"`, `"Done (12)"`, 1); got != want {
		t.Errorf("retitled:\n%s", got)
	}
	// Its own count is kept right when only the number is new.
	got = mustEdit(t)(SetRow(src, "Done", Edit{Title: "Done (12)", HasTitle: true}))
	if got != src {
		t.Errorf("own count:\n%s", got)
	}
}

// The marks a part loses on becoming quiet are its own, and so is the text.
func TestRetitleClearQuietWithMarks(t *testing.T) {
	rest := lines(`<Section title="Now and then">`, `  <Look>keep</Look>`, `  <Item id="k" look="y">K</Item>`, `</Section>`)
	for _, part := range []string{"Section", "Fold"} {
		src := lines(`<`+part+` title="Now">`, `  <Look>old</Look>`, `  <Item id="a" look="y">A</Item>`, `</`+part+`>`, rest)
		got := mustEdit(t)(SetRow(src, "Now", Edit{Title: "Later", HasTitle: true, Clear: true, Add: []string{"- x"}, Attrs: []Attr{{"quiet", "y"}}}))
		want := lines(`<`+part+` title="Later" quiet="y">`, `  <Item id="a">A</Item>`, `  - x`, `</`+part+`>`, rest)
		if got != want {
			t.Errorf("%s:\n%s", part, got)
		}
	}
}
