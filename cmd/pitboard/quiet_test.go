package main

import (
	"os"
	"strings"
	"testing"

	"github.com/qawatake/pitboard/internal/page"
	"github.com/qawatake/pitboard/internal/report"
)

const quietReport = `<Section title="Now">
  <Item id="plan" look="y">The plan
    one
    <Look>two</Look>
    three
  </Item>
  <Fold id="old" title="Old">
    <Item id="res" look="y">A result</Item>
  </Fold>
  <Item id="go" wait="you">Go on?</Item>
</Section>
<Section title="Log" quiet="y">
  <Item id="l">A line</Item>
</Section>
`

func TestQuietGoesByWhatIsRead(t *testing.T) {
	st := testStore(t)
	t.Chdir(st.Base)
	os.WriteFile(st.ReportPath(), []byte(quietReport), 0o644)
	read := func() string {
		b, _ := os.ReadFile(st.ReportPath())
		return string(b)
	}
	refuse := func(want []string, args ...string) {
		t.Helper()
		before := read()
		out, err := runOut(t, args...)
		if err == nil || out != "" || read() != before {
			t.Fatalf("%v: written: %v %q", args, err, out)
		}
		for _, w := range append(want, "not written: ") {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("%v: %v\nlacks %q", args, err, w)
			}
		}
	}
	const until = "until the person has read them"
	refuse([]string{"unread plan The plan\nunread plan L4-L4 two\n", until}, "set", "plan", "--in", "Log")
	refuse([]string{"unread plan The plan\n", until}, "set", "plan", "look=", "--clear", "state=done", "--in", "Log", "-q")
	refuse([]string{"unread res A result\n", until}, "set", "old", "--in", "Log")
	refuse([]string{"unread plan The plan\n", "unread res A result\n", until, `<Item id="go"> has wait="you"`}, "set", "Now", "quiet=y")

	// Read on the board (not sent yet) is read; the Look in plan is not.
	b := page.Open(st)
	b.MarkViewed(report.ByID(b.Report.Nodes, "plan"))
	// A row in what the person hid is not listed as unread, so it does
	// not refuse either.
	if _, _, err := b.Hide(page.SeenOf(report.ByID(b.Report.Nodes, "old")), false); err != nil {
		t.Fatal(err)
	}
	checkUnread(t, "unread plan L4-L4 two\n")
	refuse([]string{"unread plan L4-L4 two\n", until}, "set", "plan", "--in", "Log")
	if out, err := runOut(t, "set", "old", "--in", "Log"); err != nil || out != "" {
		t.Fatalf("hidden: %v %q", err, out)
	}
	b = page.Open(st)
	b.MarkViewed(report.Looks(b.Report.Nodes)[0].Lines[0])
	// Changing it in the same edit does not make it unread first.
	if out, err := runOut(t, "set", "plan", "The new plan", "state=done", "--add", "four", "--in", "Log"); err != nil || out != "" {
		t.Fatalf("read: %v %q", err, out)
	}
	const want = `  <Item id="plan" state="done">The new plan
    one

    two

    three
    four
  </Item>
`
	if s := read(); !strings.Contains(s, want) || strings.Contains(s, "ook") {
		t.Errorf("moved:\n%s", s)
	}
	if out, err := runOut(t, "check"); err != nil || out != "" {
		t.Errorf("check: %v %q", err, out)
	}
	checkUnread(t, "")
}

func TestQuietIsAnAttribute(t *testing.T) {
	st := testStore(t)
	t.Chdir(st.Base)
	const src = "<Section title=\"Log\">\n  <Item id=\"l\">A line</Item>\n</Section>\n"
	os.WriteFile(st.ReportPath(), []byte(src), 0o644)
	for _, step := range [][2]string{{"quiet=y", strings.Replace(src, `"Log"`, `"Log" quiet="y"`, 1)}, {"quiet=", src}} {
		if out, err := runOut(t, "set", "Log", step[0]); err != nil || out != "" {
			t.Fatalf("%s: %v %q", step[0], err, out)
		}
		if b, _ := os.ReadFile(st.ReportPath()); string(b) != step[1] {
			t.Errorf("%s:\n%s", step[0], b)
		}
	}
	// --quiet is -q: with a value, it was meant as the attribute.
	for _, v := range []string{"y", ""} {
		_, err := runOut(t, "set", "Log", "New title", "--quiet="+v)
		if err == nil || !strings.Contains(err.Error(), "not written") || !strings.HasSuffix(err.Error(), " write quiet="+v) {
			t.Errorf("--quiet=%s: %v", v, err)
		}
		if b, _ := os.ReadFile(st.ReportPath()); string(b) != src {
			t.Errorf("--quiet=%s wrote:\n%s", v, b)
		}
	}
	for _, args := range [][]string{{"set", "Log", "quiet=n"}, {"set", "l", "quiet=y"}, {"new", "x", "X", "quiet=y", "--in", "Log"}} {
		if _, err := runOut(t, args...); err == nil || !strings.Contains(err.Error(), "not written") {
			t.Errorf("%v: %v", args, err)
		}
	}
}
