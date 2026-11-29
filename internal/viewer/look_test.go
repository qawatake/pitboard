package viewer

import (
	"os"
	"strings"
	"testing"
)

const lookViewerReport = `<Title>t</Title>
<Section title="あなたへ">
<Item id="a" look="y">> いつ？
次に作る。
<Look>
hook が先なので、後ろにした。
- 理由 1
- 理由 2
</Look>
変わらない行。
</Item>
<Item id="z">次の行</Item>
</Section>
`

// The lines of an unread Look: a ● on the first, a │ on the others, in
// the marks' column; the Item a ● on its row. space goes into the Item
// to the Look's first line; r there reads it all.
func TestLookMarksOnScreen(t *testing.T) {
	st := testStore(t)
	os.WriteFile(st.ReportPath(), []byte(lookViewerReport), 0o644)
	a := testApp(t, st)
	pv := a.top()
	a.b.MarkViewed(a.b.Report.Nodes[1].Kids[0]) // the answer was read before
	a.render()
	if _, f := a.counts(pv); f != 1 {
		t.Fatalf("unread %d, want 1 (the Look)", f)
	}
	if rows := shown(a); !strings.Contains(rows, "● ▸ > いつ？") {
		t.Errorf("the Item's row:\n%s", rows)
	}
	a.handle(key{r: ' '})
	a.render()
	rows := shown(a)
	for _, want := range []string{"> ●     hook が先なので", "  │     · 理由 1", "  │     · 理由 2"} {
		if !strings.Contains(rows, want) {
			t.Errorf("want %q in\n%s", want, rows)
		}
	}
	for _, l := range strings.Split(rows, "\n") {
		if strings.Contains(l, "次に作る") || strings.Contains(l, "変わらない行") {
			if strings.ContainsAny(l, "●│") {
				t.Errorf("a line outside the Look is marked: %q", l)
			}
		}
	}
	wait(t, settleDelay)
	a.handle(key{r: 'r'})
	a.render()
	if _, f := a.counts(pv); f != 0 {
		t.Errorf("unread after r: %d", f)
	}
	if rows := shown(a); strings.ContainsAny(rows, "●│") {
		t.Errorf("marks after r:\n%s", rows)
	}
}
