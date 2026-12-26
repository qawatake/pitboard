package report

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"
)

// problems is "line: message" of every problem of src.
func problems(t *testing.T, src string) []string {
	t.Helper()
	_, probs, err := Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, p := range probs {
		out = append(out, p.String())
	}
	return out
}

func TestQuietAttribute(t *testing.T) {
	ok := lines(
		`<Section title="Log" quiet="y">`,
		`  <Item id="a" state="doing" status="s" note="n">a`,
		`    <quiet>an aside</quiet>`,
		`  </Item>`,
		`  <Fold title="In" id="in" quiet="y">`,
		`    <Fold title="Deep">text</Fold>`,
		`  </Fold>`,
		`  <Door id="d" path="x">d</Door>`,
		`</Section>`,
		`<Fold title="Top" quiet="y">text</Fold>`,
		`<Section title="Now">`,
		`  <Fold title="Q" quiet="y">text</Fold>`,
		`  <Item id="b" look="y" wait="you">b</Item>`,
		`  <Look>marked</Look>`,
		`</Section>`)
	if got := problems(t, ok); len(got) > 0 {
		t.Errorf("problems: %q", got)
	}
	for _, v := range []string{"n", "Y", "yes", ""} {
		for _, part := range []string{"Section", "Fold"} {
			got := problems(t, fmt.Sprintf("\n<%s title=\"T\" quiet=\"%s\">x</%s>", part, v, part))
			if len(got) != 1 || !strings.HasPrefix(got[0], "2: ") || !strings.Contains(got[0], `the only value is "y"`) {
				t.Errorf("%s quiet=%q: %q", part, v, got)
			}
		}
	}
	for _, src := range []string{
		`<Title quiet="y">x</Title>`,
		`<Item id="x" quiet="y">x</Item>`,
		`<Ask id="x" quiet="y">x` + "\n" + `<Option key="a">a</Option>` + "\n" + `<Option key="b">b</Option>` + "\n</Ask>",
		`<Ask id="x">x` + "\n" + `<Option key="a" quiet="y">a</Option>` + "\n" + `<Option key="b">b</Option>` + "\n</Ask>",
		`<Door id="x" path="p" quiet="y">x</Door>`,
		`<Notice id="x" quiet="y">x</Notice>`,
		`<Code quiet="y">` + "\nx\n</Code>",
		`<Look quiet="y">x</Look>`,
	} {
		if got := problems(t, src); len(got) != 1 || !strings.Contains(got[0], `goes on a <Section> or a <Fold>`) {
			t.Errorf("%s: %q", src, got)
		}
	}
}

func TestQuietHoldsNoMarks(t *testing.T) {
	src := lines(
		`<Section title="Log" quiet="y">`,
		`  <Item id="a" look="y">a</Item>`,
		`  <Door id="d" path="p" look="y">d</Door>`,
		`  <Look>text</Look>`,
		`  <Fold title="F" look="y">`,
		`    <Fold title="G">`,
		`      <Item id="b" wait="you">b`,
		`        <Look>`,
		`          <Code>`,
		`          x`,
		`          </Code>`,
		`        </Look>`,
		`      </Item>`,
		`      <Ask id="q" look="y">q`,
		`        <Option key="a">a</Option>`,
		`        <Option key="b">b</Option>`,
		`      </Ask>`,
		`    </Fold>`,
		`  </Fold>`,
		`</Section>`,
		`<Fold title="H" quiet="y" look="y">x</Fold>`)
	want := []string{
		`2: <Item id="a"> has look="y"`,
		`3: <Door id="d"> has look="y"`,
		`4: <Look> can't be inside quiet="y"`,
		`5: <Fold title="F"> has look="y"`,
		`7: <Item id="b"> has wait="you"`,
		`8: <Look> can't be inside quiet="y"`,
		`14: <Ask id="q"> can't be inside quiet="y"`,
		`21: <Fold title="H"> can't have both`,
	}
	got := problems(t, src)
	if len(got) != len(want) {
		t.Fatalf("problems:\n%s", strings.Join(got, "\n"))
	}
	for i, w := range want {
		if !strings.HasPrefix(got[i], w) || !strings.Contains(got[i], "off") && !strings.Contains(got[i], "move it out") {
			t.Errorf("got %q, want %q and how to fix it", got[i], w)
		}
	}
}

const quietBase = `<Section title="Now">
  <Item id="x" look="y">X
    - seen
    <Look>
      - changed
    </Look>
  </Item>
  <Item id="w" wait="you">W</Item>
  <Item id="plain">P</Item>
  <Ask id="q">Q
    <Option key="a">a</Option>
    <Option key="b">b</Option>
  </Ask>
  <Door id="d" path="p" look="y">D</Door>
  <Fold id="f" title="F" look="y">
    <Look>direct</Look>
    <Item id="fi" look="y">FI</Item>
    <Fold title="G">
      <Item id="gi">GI
        <Look>deep</Look>
      </Item>
    </Fold>
  </Fold>
</Section>
<Section title="Log" quiet="y">
  <Item id="l">L</Item>
  <Fold id="lf" title="LF">
    <Item id="li">LI</Item>
  </Fold>
</Section>
<Fold id="done" title="Done (1)" quiet="y">
  <Item id="di">DI</Item>
</Fold>`

// quietPlaces is every way to say a place in a quiet="y" part.
var quietPlaces = []Place{{In: "Log"}, {In: "Log", Top: true}, {Before: "l"}, {After: "l"}, {In: "lf"}, {After: "li"}, {In: "done"}}

func refused(t *testing.T, err error) *EditError {
	t.Helper()
	var e *EditError
	if !errors.As(err, &e) || !strings.HasPrefix(e.Error(), "not written: ") {
		t.Fatalf("not refused: %v", err)
	}
	return e
}

func TestNewInQuiet(t *testing.T) {
	for _, p := range quietPlaces {
		got := mustEdit(t)(NewItem(quietBase, "n", "N", Edit{Place: p, Add: []string{"- a"}}))
		if s := section(t, got, "n"); s != lines(`<Item id="n">N`, `  - a`, `</Item>`) {
			t.Errorf("%+v: %s", p, s)
		}
		if q := mustEdit(t)(NewItem(quietBase, "n", "N", Edit{Place: p, Add: []string{"- a"}, Quiet: true})); q != got {
			t.Errorf("%+v: -q differs", p)
		}
		for _, a := range []Attr{{"look", "y"}, {"wait", "you"}} {
			_, err := NewItem(quietBase, "n", "N", Edit{Place: p, Attrs: []Attr{a}})
			if e := refused(t, err); len(e.Probs) != 1 || !strings.Contains(e.Probs[0], a.Name) {
				t.Errorf("%+v %s: %v", p, a.Name, err)
			}
		}
		_, err := NewAsk(quietBase, "n", "N?", []Attr{{"a", "a"}, {"b", "b"}}, p)
		if e := refused(t, err); !strings.Contains(e.Error(), "move it out") {
			t.Errorf("%+v ask: %v", p, err)
		}
	}
	// Beside a quiet Fold is outside it.
	for _, p := range []Place{{Before: "done"}, {After: "done"}} {
		got := mustEdit(t)(NewItem(quietBase, "n", "N", Edit{Place: p}))
		if s := section(t, got, "n"); s != `<Item id="n" look="y">N</Item>` {
			t.Errorf("%+v: %s", p, s)
		}
	}
	if _, err := NewItem(quietBase, "n", "N", Edit{Place: Place{In: "Now"}, Attrs: []Attr{{"quiet", "y"}}}); err == nil {
		t.Error("quiet on an Item is written")
	}
}

// A quiet Fold left open does not make the Sections after it quiet.
func TestUnclosedQuietFold(t *testing.T) {
	src := lines(
		`<Section title="Log">`,
		`  <Fold title="F" quiet="y">`,
		`    text`,
		`</Section>`,
		`<Section title="Now">`,
		`  <Item id="a">A</Item>`,
		`  <Item id="m" look="y">M</Item>`,
		`</Section>`)
	for _, p := range []Place{{In: "Now"}, {In: "Now", Top: true}, {Before: "a"}, {After: "a"}} {
		got, err := NewItem(src, "n", "N", Edit{Place: p})
		if err != nil {
			t.Fatal(err)
		}
		if s := section(t, got, "n"); s != `<Item id="n" look="y">N</Item>` {
			t.Errorf("%+v new: %s", p, s)
		}
		if got, err = SetRow(src, "m", Edit{Place: p}); err != nil {
			t.Fatal(err)
		}
		if s := section(t, got, "m"); s != `<Item id="m" look="y">M</Item>` {
			t.Errorf("%+v moved: %s", p, s)
		}
	}
}

func TestSetInQuietMarksNothing(t *testing.T) {
	for _, id := range []string{"l", "li", "lf", "done", "Log"} {
		e := Edit{Title: "New", HasTitle: true, Add: []string{"- a"}, Clear: true}
		if id == "Log" {
			e.HasTitle = false
		}
		got := mustEdit(t)(SetRow(quietBase, id, e))
		e.Quiet = true
		if q := mustEdit(t)(SetRow(quietBase, id, e)); q != got {
			t.Errorf("%s: marked without -q:\n%s", id, got)
		}
	}
	for _, id := range []string{"l", "lf", "done"} {
		_, err := SetRow(quietBase, id, Edit{Attrs: []Attr{{"look", "y"}}})
		refused(t, err)
	}
	_, err := SetRow(quietBase, "l", Edit{Attrs: []Attr{{"wait", "you"}}})
	refused(t, err)
	_, err = SetRow(quietBase, "Log", Edit{Attrs: []Attr{{"quiet", "n"}}})
	refused(t, err)
}

func TestMoveIntoQuiet(t *testing.T) {
	for _, p := range quietPlaces {
		got := mustEdit(t)(SetRow(quietBase, "x", Edit{Place: p}))
		if s := section(t, got, "x"); s != lines(`<Item id="x">X`, `  - seen`, `  - changed`, `</Item>`) {
			t.Errorf("%+v:\n%s", p, s)
		}
		got = mustEdit(t)(SetRow(quietBase, "d", Edit{Place: p}))
		if s := section(t, got, "d"); s != `<Door id="d" path="p">D</Door>` {
			t.Errorf("%+v:\n%s", p, s)
		}
		_, err := SetRow(quietBase, "q", Edit{Place: p})
		refused(t, err)
		_, err = SetRow(quietBase, "w", Edit{Place: p})
		refused(t, err)
		mustEdit(t)(SetRow(quietBase, "w", Edit{Place: p, Attrs: []Attr{{"wait", ""}}}))
		// A mark asked for in the same edit is not one to take off.
		_, err = SetRow(quietBase, "x", Edit{Place: p, Attrs: []Attr{{"look", "y"}}})
		refused(t, err)
	}
	got := mustEdit(t)(SetRow(quietBase, "f", Edit{Place: Place{In: "Log"}}))
	if s := section(t, got, "f"); s != lines(
		`<Fold id="f" title="F">`,
		`  direct`,
		`  <Item id="fi">FI</Item>`,
		`  <Fold title="G">`,
		`    <Item id="gi">GI`,
		`      deep`,
		`    </Item>`,
		`  </Fold>`,
		`</Fold>`) {
		t.Errorf("fold:\n%s", s)
	}
	// Changed at the same time: nothing new is marked either.
	got = mustEdit(t)(SetRow(quietBase, "x", Edit{Title: "Y", HasTitle: true, Add: []string{"- more"}, Attrs: []Attr{{"state", "done"}}, Place: Place{In: "done"}}))
	if s := section(t, got, "x"); s != lines(`<Item id="x" state="done">Y`, `  - seen`, `  - changed`, `  - more`, `</Item>`) {
		t.Errorf("changed and moved:\n%s", s)
	}
	if !strings.Contains(got, `title="Done (2)" quiet="y"`) {
		t.Errorf("not counted:\n%s", got)
	}
}

func TestMoveOutOfQuiet(t *testing.T) {
	out := Place{In: "Now"}
	got := mustEdit(t)(SetRow(quietBase, "l", Edit{Place: out}))
	if s := section(t, got, "l"); s != `<Item id="l">L</Item>` {
		t.Errorf("moved: %s", s)
	}
	got = mustEdit(t)(SetRow(quietBase, "l", Edit{Place: out, Title: "New", HasTitle: true, Add: []string{"- a"}}))
	if s := section(t, got, "l"); s != lines(`<Item id="l" look="y">New`, `  <Look>`, `  - a`, `  </Look>`, `</Item>`) {
		t.Errorf("moved and changed:\n%s", s)
	}
	got = mustEdit(t)(SetRow(quietBase, "done", Edit{Place: out, Title: "New", HasTitle: true}))
	if !strings.Contains(got, `<Fold id="done" title="New" quiet="y">`) {
		t.Errorf("a quiet Fold moved:\n%s", got)
	}
}

func TestUnreadRefusesQuiet(t *testing.T) {
	// unread says the marks on or in these are not read.
	unread := func(ids ...string) func([]*Node) map[*Node]string {
		return func(nodes []*Node) map[*Node]string {
			out := map[*Node]string{}
			for _, id := range ids {
				if n := ByID(nodes, id); n != nil {
					out[n] = "unread " + id
					for _, l := range LooksIn(n) {
						out[l.Lines[0]] = "unread look in " + id
					}
				}
			}
			return out
		}
	}
	in := Place{In: "Log"}
	for _, tc := range []struct {
		name, id string
		e        Edit
		want     []string
		probs    int
	}{
		{"row and Look", "x", Edit{Place: in, Unread: unread("x")}, []string{"unread x", "unread look in x"}, 0},
		{"-q", "d", Edit{Place: in, Quiet: true, Unread: unread("d")}, []string{"unread d"}, 0},
		{"look taken off", "d", Edit{Place: in, Attrs: []Attr{{"look", ""}}, Unread: unread("d")}, []string{"unread d"}, 0},
		{"cleared", "gi", Edit{Place: in, Clear: true, Unread: unread("gi")}, []string{"unread look in gi"}, 0},
		{"deep in a Fold", "f", Edit{Place: in, Unread: unread("fi", "gi")}, []string{"unread fi", "unread look in gi"}, 0},
		{"every reason", "Now", Edit{Attrs: []Attr{{"quiet", "y"}}, Unread: unread("d", "fi")}, []string{"unread d", "unread fi"}, 2},
		{"the Fold itself", "f", Edit{Attrs: []Attr{{"quiet", "y"}}, Unread: unread("f")}, []string{"unread f", "unread look in f"}, 0},
	} {
		_, err := SetRow(quietBase, tc.id, tc.e)
		e := refused(t, err)
		if strings.Join(e.Unread, "|") != strings.Join(tc.want, "|") || len(e.Probs) != tc.probs {
			t.Errorf("%s: %v", tc.name, err)
		}
		if strings.Contains(strings.Split(e.Error(), "not written: the edit")[0], "look") && !strings.Contains(strings.Join(tc.want, ""), "look") {
			t.Errorf("%s: points at taking the mark off: %v", tc.name, err)
		}
	}
	// Not asked when nothing becomes quiet.
	never := func([]*Node) map[*Node]string { t.Error("asked what is unread"); return nil }
	mustEdit(t)(SetRow(quietBase, "x", Edit{Place: Place{After: "d"}, Unread: never}))
	mustEdit(t)(SetRow(quietBase, "l", Edit{Place: Place{In: "done"}, Unread: never}))
}

func TestSetQuiet(t *testing.T) {
	on := Edit{Attrs: []Attr{{"quiet", "y"}}}
	off := Edit{Attrs: []Attr{{"quiet", ""}}}
	got := mustEdit(t)(SetRow(quietBase, "f", on))
	if strings.Contains(section(t, got, "f"), "ook") {
		t.Errorf("marks left:\n%s", got)
	}
	got = mustEdit(t)(SetRow(got, "f", off))
	if s := section(t, got, "f"); strings.Contains(s, "ook") || strings.Contains(s, "quiet") {
		t.Errorf("quiet taken off:\n%s", s)
	}
	_, err := SetRow(quietBase, "Now", on)
	if e := refused(t, err); len(e.Probs) != 2 {
		t.Errorf("the Ask and the wait: %v", err)
	}
	// Without marks, on and off again is the report as it was; what is
	// added goes by how it ends up.
	src := lines(`<Section title="S">`, `  <Item id="a">A</Item>`, `</Section>`)
	quiet := mustEdit(t)(SetRow(src, "S", on))
	if back := mustEdit(t)(SetRow(quiet, "S", off)); back != src {
		t.Errorf("not as it was:\n%s", back)
	}
	add := func(e Edit) Edit { e.Add = []string{"L"}; return e }
	if got := mustEdit(t)(SetRow(src, "S", add(on))); strings.Contains(got, "<Look>") {
		t.Errorf("marked:\n%s", got)
	}
	if got := mustEdit(t)(SetRow(quiet, "S", add(off))); !strings.Contains(got, "<Look>") {
		t.Errorf("not marked:\n%s", got)
	}
	// Marks written into a quiet part by hand are the AI's to fix.
	broken := strings.Replace(quiet, `id="a"`, `id="a" look="y"`, 1)
	if got, err := SetRow(broken, "S", on); err != nil || got != broken {
		t.Errorf("a mark in a quiet part: %v\n%s", err, got)
	}
}

// Taking a <Look> off leaves its lines reading as they did.
func TestQuietKeepsReading(t *testing.T) {
	for name, body := range map[string][]string{
		"paragraphs, one line":  {`one`, `<Look>two</Look>`, `three`},
		"paragraphs, own lines": {`one`, `<Look>`, `two`, `</Look>`, `three`},
		"paragraphs, deeper":    {`one`, `<Look>`, `  two`, `  more`, `</Look>`, `three`},
		"text on the tags":      {`one`, `<Look>two`, `more</Look>`, `three`},
		"list, same depth":      {`- one`, `<Look>`, `- two`, `  - in two`, `</Look>`, `- three`},
		"list, deeper":          {`- one`, `<Look>`, `  - two`, `    - in two`, `</Look>`, `- three`},
		"nested list":           {`- one`, `  <Look>`, `    - in one`, `  </Look>`, `  - also`, `- two`},
		"paragraph after list":  {`- one`, `<Look>`, `  two`, `</Look>`, `- three`},
		"list after paragraph":  {`one`, `<Look>`, `  - two`, `</Look>`, `three`},
		"continued after it":    {`<Look>`, `- one  `, `</Look>`, `  goes on`},
		"code":                  {`one`, `<Look>`, `  two`, `  <Code lang="diff">`, `  -a`, ``, `      b`, ` c`, `  </Code>`, `</Look>`, `three`},
		"only code":             {`<Look>`, `  <Code>`, `    a`, ``, `  b`, `  </Code>`, `</Look>`, `one`},
		"code first":            {`<Look>`, `<Code>`, `a`, `</Code>`, `  two`, `</Look>`, `one`},
		"side by side":          {`<Look>one</Look>`, `<Look>two</Look>`, `<Look>`, `  - a`, `</Look>`, `<Look>- b</Look>`},
		"numbered":              {`1. one`, `<Look>`, `  2. two`, `     - in two`, `</Look>`, `3. three`},
		"line breaks":           {`one  `, `<Look>`, `  two  `, `  more\`, `  last  `, `</Look>`, `three`},
		"blank lines":           {`one`, ``, `<Look>`, ``, `two`, ``, `more`, `</Look>`, ``, `three`},
		"head words":            {`**a**: one`, `<Look>**b**: two</Look>`, `**c**`, `<Look>three</Look>`},
		"marks across lines":    {`one`, `<Look>`, `two <ok>a`, `b</ok> c</Look>`, `three`},
	} {
		for _, open := range []string{`<Item id="p">title`, `<Section title="P">`, `<Fold title="P" id="p">`} {
			tag, _ := splitTag(open)
			src := open + "\n  " + strings.Join(body, "\n  ") + "\n</" + tag.name + ">"
			id := "p"
			edit := Edit{Attrs: []Attr{{"quiet", "y"}}}
			if tag.name == "Item" {
				src += "\n" + `<Fold title="Log" id="log" quiet="y"></Fold>`
				src = strings.Replace(src, "></Fold>", ">\n</Fold>", 1)
				edit = Edit{Place: Place{In: "log"}}
			}
			t.Run(name+"/"+tag.name, func(t *testing.T) {
				got := mustEdit(t)(SetRow(src, id, edit))
				if strings.Contains(got, "Look>") {
					t.Fatalf("tags left:\n%s", got)
				}
				before, probs, _ := Parse(src)
				if len(probs) > 0 {
					t.Fatalf("the test is wrong: %v", probs)
				}
				after, _, _ := Parse(got)
				said := func(ns []*Node) string {
					var b strings.Builder
					c, _ := Container(ns, id)
					top := ByID(ns, id)
					if top == nil {
						top = c
					}
					WalkDeep([]*Node{top}, func(n *Node) {
						fmt.Fprintf(&b, "%d %d %q %q %q %q\n", n.Kind, n.Level, n.Num, n.Text, n.Code, Target(n))
					})
					// A row moved is indented anew (in a mark across lines too).
					return regexp.MustCompile(`\\n +`).ReplaceAllString(b.String(), `\n`)
				}
				if a, b := said(before), said(after); a != b {
					t.Errorf("reads otherwise:\n%s\nbefore:\n%s\nafter:\n%s", got, a, b)
				}
			})
		}
	}
}
