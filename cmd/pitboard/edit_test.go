package main

import (
	"os"
	"strings"
	"testing"
)

func runOut(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out strings.Builder
	err := run(append([]string{"-s", "s1"}, args...), &out)
	return out.String(), err
}

func TestShowOutline(t *testing.T) {
	st := testStore(t)
	t.Chdir(st.Base)
	src := `<Title>Ship</Title>
<Section title="Now">
- one
- two
</Section>
<Section title="For you">
  <Ask id="unit">Which unit?
    <Option key="a">session</Option>
    <Option key="b">project</Option>
  </Ask>
  <Item id="a-q" look="y">> When does the CLI come? It comes after the viewer is done and tested</Item>
  <Door id="pr" url="https://example.com/pull/1">The pull request</Door>
</Section>
<Fold id="decided" title="Decided (1)">
  <Item id="r" status="待ち" wait="you">Rule</Item>
</Fold>
`
	os.WriteFile(st.ReportPath(), []byte(src), 0o644)
	got, err := runOut(t, "show")
	want := `# Ship
## Now
(2 lines)
## For you
?unit ask: Which unit?
●a-q > When does the CLI come? It comes afte…
pr door: The pull request
[Fold decided] Decided (1)
  r [待ち wait=you] Rule
`
	if err != nil || got != want {
		t.Errorf("show: %v\ngot:\n%swant:\n%s", err, got, want)
	}
	got, err = runOut(t, "show", "a-q")
	if err != nil || got != `<Item id="a-q" look="y">> When does the CLI come? It comes after the viewer is done and tested</Item>`+"\n" {
		t.Errorf("show a-q: %v %q", err, got)
	}
}

func TestRowCommands(t *testing.T) {
	st := testStore(t)
	t.Chdir(st.Base)
	read := func() string {
		b, _ := os.ReadFile(st.ReportPath())
		return string(b)
	}
	steps := []struct {
		args []string
		want string // in the report afterwards
	}{
		{[]string{"set", "hook", "state=doing", "status=待ち", "--add", "- a=b is text here", "-q"},
			"<Item id=\"hook\" state=\"doing\" status=\"待ち\">hook を入れるか決める\n  - a=b is text here\n</Item>"},
		{[]string{"set", "hook", "新しい題", "note=理由"},
			`<Item id="hook" state="doing" status="待ち" note="理由" look="y">新しい題`},
		{[]string{"set", "hook", "--title", "state=done is a title", "-q"},
			`look="y">state=done is a title`},
		{[]string{"new", "n1", "足した行", "--in", "あなた", "--top", "-q"},
			"<Section title=\"あなたへ\">\n<Item id=\"n1\">足した行</Item>\n<Ask id=\"unit\">"},
		{[]string{"ask", "q2", "どちら？", "a=甲", "b=乙", "--after=n1"},
			"<Item id=\"n1\">足した行</Item>\n<Ask id=\"q2\">どちら？\n  <Option key=\"a\">甲</Option>\n  <Option key=\"b\">乙</Option>\n</Ask>\n"},
		{[]string{"rm", "q2", "n1"}, "<Section title=\"あなたへ\">\n<Ask id=\"unit\">"},
	}
	for _, s := range steps {
		out, err := runOut(t, s.args...)
		if err != nil {
			t.Fatalf("%v: %v %s", s.args, err, out)
		}
		if !strings.Contains(read(), s.want) {
			t.Fatalf("%v:\n%s\nlacks:\n%s", s.args, read(), s.want)
		}
	}
	before := read()
	for _, args := range [][]string{
		{"set", "hook", "state=bogus"},
		{"set", "hook", "two", "titles"},
		{"set", "hook", "--in"},
		{"set", "hook", "--nope"},
		{"new", "n2", "no place"},
		{"ask", "q3", "one option?", "a=x", "--in", "あなた"},
		{"rm"},
		{"show", "a", "b"},
	} {
		if _, err := runOut(t, args...); err == nil {
			t.Errorf("%v: no error", args)
		}
	}
	if read() != before {
		t.Errorf("a refused edit wrote:\n%s", read())
	}
	out, err := runOut(t, "set", "hook", "state=bogus")
	if err == nil || !strings.Contains(err.Error(), "not written") || out != "" {
		t.Errorf("refusal: %v %q", err, out)
	}
}
