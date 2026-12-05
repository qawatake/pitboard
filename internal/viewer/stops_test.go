package viewer

import (
	"flag"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/qawatake/pitboard/internal/report"
)

// The terminal's stops for a report of one's own, for scripts/web-probe.mjs
// (its check "stops": the browser stops at the very same lines):
//
//	go test ./internal/viewer -run TestStopsOf -stops-report R -stops-out O
//
// writes to O the keys of the lines j and k stop at on report R, one a
// line (a newline in a key written as \n), in order, as the viewer first
// shows it; then, after a line of "--", with every line that opens opened
// (enter on each, as the person would; a Notice stays as it is).
var (
	stopsReport = flag.String("stops-report", "", "the report to list the stops of (TestStopsOf)")
	stopsOut    = flag.String("stops-out", "", "where TestStopsOf writes them")
)

func TestStopsOf(t *testing.T) {
	if *stopsReport == "" {
		t.Skip("no -stops-report")
	}
	src, err := os.ReadFile(*stopsReport)
	if err != nil {
		t.Fatal(err)
	}
	st := testStore(t)
	if err := os.WriteFile(st.ReportPath(), src, 0o644); err != nil {
		t.Fatal(err)
	}
	a := testApp(t, st)
	a.t.w, a.t.h = 100, 40
	wait(t, time.Hour)
	pv := a.top()
	a.render()
	out := append(pv.navKeys(), "--")
	openEvery(a, pv)
	out = append(out, pv.navKeys()...)
	for i, k := range out {
		out[i] = strings.ReplaceAll(k, "\n", `\n`) // a code block's key holds its lines
	}
	if err := os.WriteFile(*stopsOut, []byte(strings.Join(out, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// openEvery opens every line that opens but a Notice, outermost first (an
// opened Fold shows more).
func openEvery(a *app, pv *view) {
	for again := true; again; {
		again = false
		var closed []string
		pv.stops(func(n *report.Node) {
			if n.Kind != report.KindNotice && !pv.open[n.Key] && a.b.CanOpen(n, pv.showHidden) {
				closed = append(closed, n.Key)
			}
		})
		for _, k := range closed {
			pv.open[k], again = true, true
		}
		a.render()
	}
}
