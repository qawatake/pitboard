package main

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/qawatake/pitboard/internal/board"
	"github.com/qawatake/pitboard/internal/page"
	"github.com/qawatake/pitboard/internal/report"
)

func checkUnread(t *testing.T, want string) {
	t.Helper()
	var out strings.Builder
	err := run([]string{"-s", "s1", "unread"}, &out)
	if err != nil || out.String() != want {
		t.Fatalf("unread: %v\ngot:\n%swant:\n%s", err, out.String(), want)
	}
}

func TestUnreadSourcesAndRanges(t *testing.T) {
	st := testStore(t)
	t.Chdir(st.Base)
	const src = `<Fold title="Release">
  <Item id="plan" look="y">**Release plan**
    <Look>
      <Code>
        run checks
        publish
      </Code>
    </Look>
  </Item>
  <Item id="wait" wait="you">Deploy</Item>
  <Fold title="Later" id="later">
    <Look>Hidden text</Look>
  </Fold>
</Fold>
<Look>Top level</Look>
<Fold title="More" look="y">
  <Look>
    - Hide me
    - Visible
  </Look>
</Fold>
`
	write := func(src string) {
		t.Helper()
		if err := os.WriteFile(st.ReportPath(), []byte(src), 0644); err != nil {
			t.Fatal(err)
		}
	}
	// The person hid this list line before it was wrapped in Look.
	write(strings.Replace(src, "  <Look>\n    - Hide me\n    - Visible\n  </Look>", "  - Hide me\n  - Visible", 1))
	b := page.Open(st)
	report.WalkDeep(b.Report.Nodes, func(n *report.Node) {
		if n.ID == "later" || n.Title() == "Hide me" {
			if _, _, err := b.Hide(page.SeenOf(n), false); err != nil {
				t.Fatal(err)
			}
		}
	})
	write(src)
	const want = "unread plan Release plan\nunread plan L3-L8 run checks\nunread - L15-L15 Top level\nunread - More\nunread - L17-L20 Visible\n"
	checkUnread(t, want)
	write("\n" + src)
	checkUnread(t, strings.NewReplacer("L3-L8", "L4-L9", "L15-L15", "L16-L16", "L17-L20", "L18-L21").Replace(want))
}

func TestUnreadAwaitingAndDelivery(t *testing.T) {
	st := testStore(t)
	t.Chdir(st.Base)
	src, err := os.ReadFile(st.ReportPath())
	if err != nil {
		t.Fatal(err)
	}
	writeAsk := func(title string) {
		t.Helper()
		s := strings.Replace(string(src), `<Ask id="unit">ページの単位`, `<Ask id="unit" look="y">`+title, 1)
		if err := os.WriteFile(st.ReportPath(), []byte(s), 0644); err != nil {
			t.Fatal(err)
		}
	}
	writeAsk("Choose a unit")
	b := page.Open(st)
	n := report.ByID(b.Report.Nodes, "unit")
	seen := page.SeenOf(n)
	checkUnread(t, "awaiting unit Choose a unit\n")
	if _, err := b.ReadAll("A"); err != nil {
		t.Fatal(err)
	}
	checkUnread(t, "awaiting unit Choose a unit\n")
	if _, err := b.React(seen, "a"); err != nil {
		t.Fatal(err)
	}
	checkUnread(t, "")
	if _, err := b.Clear(seen); err != nil {
		t.Fatal(err)
	}
	checkUnread(t, "awaiting unit Choose a unit\n")
	if _, err := st.Append(board.Event{Op: "thought", Text: "sent message"}); err != nil {
		t.Fatal(err)
	}
	sendAll(st)
	if _, err := b.Comment("unit", n.Title(), "draft comment"); err != nil {
		t.Fatal(err)
	}
	checkUnread(t, "")
	writeAsk("Choose a new unit")

	snapshot := func() map[string]string {
		t.Helper()
		files, err := os.ReadDir(st.Dir)
		if err != nil {
			t.Fatal(err)
		}
		snap := map[string]string{}
		for _, f := range files {
			data, err := os.ReadFile(filepath.Join(st.Dir, f.Name()))
			if err != nil {
				t.Fatal(err)
			}
			snap[f.Name()] = string(data)
		}
		return snap
	}
	before := snapshot()
	for range 2 {
		checkUnread(t, "awaiting unit Choose a new unit\n")
	}
	if !maps.Equal(before, snapshot()) {
		t.Fatal("unread changed session files")
	}
	var out strings.Builder
	if err := run([]string{"-s", "s1", "changes"}, &out); err != nil || !strings.Contains(out.String(), "sent message") || strings.Contains(out.String(), "draft comment") {
		t.Fatalf("changes: %v %q", err, out.String())
	}
}

func TestUnreadReportErrors(t *testing.T) {
	st := testStore(t)
	t.Chdir(st.Base)
	var out strings.Builder
	checkError := func(session, contains string) {
		t.Helper()
		err := run([]string{"-s", session, "unread"}, &out)
		if err == nil || !strings.Contains(err.Error(), contains) || out.Len() != 0 {
			t.Fatalf("unread: %v %q", err, out.String())
		}
	}
	checkError("absent", "no session")
	if _, err := os.Stat(board.Open(st.Base, "absent").Dir); !os.IsNotExist(err) {
		t.Fatalf("absent session: %v", err)
	}
	if err := os.WriteFile(st.ReportPath(), []byte("<Look>Partial</Look>\n"+badReport), 0644); err != nil {
		t.Fatal(err)
	}
	checkError("s1", "pitboard -s s1 check")
	if err := os.WriteFile(st.ReportPath(), []byte("<Item id=\"x\" look=\"y\">Title\n<bad>x</warn>\n</Item>"), 0644); err != nil {
		t.Fatal(err)
	}
	checkUnread(t, "unread x Title\n") // inline-mark warnings still allow the board to be shown
	if err := os.WriteFile(st.ReportPath(), nil, 0644); err != nil {
		t.Fatal(err)
	}
	checkUnread(t, "")
	if err := os.Remove(st.ReportPath()); err != nil {
		t.Fatal(err)
	}
	checkError("s1", "missing report")
	if err := os.Mkdir(st.ReportPath(), 0755); err != nil {
		t.Fatal(err)
	}
	checkError("s1", "report.md")
}
