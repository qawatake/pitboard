package viewer

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/qawatake/pitboard/internal/page"
)

const copySrc = "<Title>題</Title>\n" +
	"<Section title=\"s\">\n" +
	"<Item id=\"one\">`go test ./...` を流す</Item>\n" +
	"<Item id=\"many\">`make` と `make i` のどちらか\n" +
	"  <Code>\n" +
	"  func f() {\n" +
	"  \treturn  1\n" +
	"  }\n" +
	"  </Code>\n" +
	"</Item>\n" +
	"<Item id=\"none\">コードの無い行</Item>\n" +
	"</Section>\n"

// copied replaces the clipboard for the test: what y put there (the
// system's command), and what went to the terminal.
func copied(t *testing.T, a *app) (*[]string, *bytes.Buffer) {
	t.Helper()
	var got []string
	prev := clipboardWrite
	clipboardWrite = func(_ context.Context, s string) error { got = append(got, s); return nil }
	t.Cleanup(func() { clipboardWrite = prev })
	var out bytes.Buffer
	a.t.out = &out
	return &got, &out
}

func copyApp(t *testing.T) *app {
	st := testStore(t)
	os.WriteFile(st.ReportPath(), []byte(copySrc), 0o644)
	a := testApp(t, st)
	a.render()
	return a
}

// One piece of code on the line: y copies it at once, through the system's
// command and OSC 52, and says so.
func TestCopyOnePiece(t *testing.T) {
	a := copyApp(t)
	got, out := copied(t, a)
	a.top().cur = "one"
	a.handle(key{r: 'y'})
	if len(*got) != 1 || (*got)[0] != "go test ./..." {
		t.Fatalf("copied %q", *got)
	}
	if want := "\x1b]52;c;" + base64.StdEncoding.EncodeToString([]byte("go test ./...")) + "\x07"; out.String() != want {
		t.Errorf("OSC 52: %q, want %q", out.String(), want)
	}
	if a.msg != page.MsgCopied("go test ./...") || a.msg != "コピーしました (1 行)" {
		t.Errorf("msg %q", a.msg)
	}
	if a.copying != nil {
		t.Error("y with one piece waits for a letter")
	}
}

// Several pieces: letters before each (the Code block's in the mark
// column of its first row) and in the list at the bottom; the letter
// copies that piece, exactly as written (tabs kept); esc leaves.
func TestCopyPicksALetter(t *testing.T) {
	a := copyApp(t)
	got, _ := copied(t, a)
	pv := a.top()
	pv.cur = "many"
	// Closed: only the title's two spans.
	a.handle(key{r: 'y'})
	if len(a.copying) != 2 {
		t.Fatalf("closed row: %d pieces", len(a.copying))
	}
	a.handle(key{name: "esc"})
	if a.copying != nil || len(*got) != 0 {
		t.Fatalf("esc: copying %v, copied %q", a.copying, *got)
	}

	pv.open["many"] = true
	a.render()
	a.handle(key{r: 'y'})
	if len(a.copying) != 3 || len(*got) != 0 {
		t.Fatalf("open row: %d pieces, copied %q", len(a.copying), *got)
	}
	ls, _ := screen(t, a)
	all := plainLines(ls)
	if i := rowOf(ls, "のどちらか"); i < 0 || !strings.Contains(ls[i], "amake と bmake i") {
		t.Errorf("no letters before the code spans:\n%s", all)
	}
	if i := rowOf(ls, "func f() {"); i < 0 || !strings.Contains(ls[i], "c func f() {") {
		t.Errorf("no letter beside the Code block:\n%s", all)
	}
	if b := ls[len(ls)-1]; !strings.Contains(b, "esc やめる") || !strings.Contains(b, "a make") || !strings.Contains(b, "c func f() {") {
		t.Errorf("bottom while y waits: %q", b)
	}
	a.handle(key{r: 'c'})
	want := "func f() {\n\treturn  1\n}"
	if len(*got) != 1 || (*got)[0] != want {
		t.Fatalf("copied %q, want %q", *got, want)
	}
	if a.msg != "コピーしました (3 行)" || a.copying != nil {
		t.Errorf("msg %q, copying %v", a.msg, a.copying)
	}
	ls, _ = screen(t, a)
	if strings.Contains(plainLines(ls), "amake") {
		t.Error("letters stay after the copy")
	}

	// b: the second span.
	a.handle(key{r: 'y'})
	a.handle(key{r: 'b'})
	if len(*got) != 2 || (*got)[1] != "make i" {
		t.Errorf("b copied %q", *got)
	}
	// A key no piece has leaves, copying nothing.
	a.handle(key{r: 'y'})
	a.handle(key{r: 'z'})
	if len(*got) != 2 || a.copying != nil {
		t.Errorf("z copied %q", *got)
	}
}

// On the Code block's own line, y copies it at once.
func TestCopyCodeLine(t *testing.T) {
	a := copyApp(t)
	got, _ := copied(t, a)
	pv := a.top()
	pv.open["many"] = true
	a.render()
	var key0 string
	for _, k := range pv.navKeys() {
		if n := pv.nodeAt(k); n != nil && len(n.Code) > 0 {
			key0 = k
		}
	}
	if key0 == "" {
		t.Fatal("the Code block is no stop")
	}
	pv.cur = key0
	a.handle(key{r: 'y'})
	if len(*got) != 1 || (*got)[0] != "func f() {\n\treturn  1\n}" {
		t.Errorf("copied %q", *got)
	}
}

// No code: y says so and copies nothing. A failing command is no failure
// to copy: OSC 52 went.
func TestCopyNoneAndFailure(t *testing.T) {
	a := copyApp(t)
	got, out := copied(t, a)
	a.top().cur = "none"
	a.handle(key{r: 'y'})
	if a.msg != page.MsgNoCode || len(*got) != 0 || out.Len() != 0 {
		t.Errorf("msg %q, copied %q, out %q", a.msg, *got, out.String())
	}
	clipboardWrite = func(context.Context, string) error { return errors.New("exit status 1") }
	a.top().cur = "one"
	a.handle(key{r: 'y'})
	if a.msg != "コピーしました (1 行)" || !strings.Contains(out.String(), "\x1b]52;c;") {
		t.Errorf("msg %q, out %q", a.msg, out.String())
	}
}

// A command that forks a child keeping its output (as xclip and wl-copy
// do) does not hold the viewer: runClip returns once the command exits;
// one that does not exit is stopped at the timeout.
func TestRunClipReturns(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	start := time.Now()
	if err := runClip(context.Background(), []string{"sh", "-c", "sleep 5 & exit 0"}, "x"); err != nil {
		t.Errorf("forking command: %v", err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("forking command held runClip for %v", d)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start = time.Now()
	runClip(ctx, []string{"sh", "-c", "sleep 5"}, "x")
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("hanging command held runClip for %v", d)
	}
}

// A paragraph with two code spans: y letters them, and the letter picks.
func TestCopyParagraphPicks(t *testing.T) {
	st := testStore(t)
	os.WriteFile(st.ReportPath(), []byte("<Title>t</Title>\n<Section title=\"s\">\n`make` か `make i` で入れる。\n</Section>\n"), 0o644)
	a := testApp(t, st)
	a.render()
	got, _ := copied(t, a)
	pv := a.top()
	for _, k := range pv.navKeys() {
		if n := pv.nodeAt(k); n != nil && strings.Contains(n.Text, "make i") {
			pv.cur = k
		}
	}
	a.handle(key{r: 'y'})
	if len(a.copying) != 2 || len(*got) != 0 {
		t.Fatalf("pieces %d, copied %q", len(a.copying), *got)
	}
	ls, _ := screen(t, a)
	if i := rowOf(ls, "で入れる"); i < 0 || !strings.Contains(ls[i], "amake か bmake i") {
		t.Errorf("no letters:\n%s", plainLines(ls))
	}
	a.handle(key{r: 'b'})
	if len(*got) != 1 || (*got)[0] != "make i" {
		t.Errorf("copied %q", *got)
	}
}

// The clipboard command follows the display: wl-copy only under Wayland,
// xclip only under X11 (an X11 desktop with wl-copy installed copies with
// xclip), pbcopy on macOS, none without a display (OSC 52 only).
func TestClipCommands(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	for _, c := range []struct {
		goos string
		env  map[string]string
		want string
	}{
		{"darwin", nil, "pbcopy"},
		{"linux", map[string]string{"WAYLAND_DISPLAY": "wayland-0", "DISPLAY": ":0"}, "wl-copy xclip"},
		{"linux", map[string]string{"DISPLAY": ":0"}, "xclip"},
		{"linux", map[string]string{"WAYLAND_DISPLAY": "wayland-0"}, "wl-copy"},
		{"linux", nil, ""},
	} {
		var got []string
		for _, cmd := range clipCommands(c.goos, env(c.env)) {
			got = append(got, cmd[0])
		}
		if g := strings.Join(got, " "); g != c.want {
			t.Errorf("%s %v: %q, want %q", c.goos, c.env, g, c.want)
		}
	}
}

// A rewrite that leaves the report as it was (a set to the same value)
// keeps y waiting, and its letters stay on the rows: Load keeps the nodes
// the letters are drawn by.
func TestCopyLettersSurviveSameRewrite(t *testing.T) {
	st := testStore(t)
	os.WriteFile(st.ReportPath(), []byte(copySrc), 0o644)
	a := testApp(t, st)
	a.render()
	pv := a.top()
	pv.cur = "many"
	a.handle(key{r: 'y'})
	if len(a.copying) != 2 {
		t.Fatalf("%d pieces", len(a.copying))
	}
	later := time.Now().Add(2 * time.Second)
	os.Chtimes(st.ReportPath(), later, later)
	a.tickReload()
	if a.copying == nil {
		t.Fatal("the same report left y")
	}
	// The letters are drawn by node: the line's node still has them (the
	// rows may be drawn again at any time, on a resize say).
	if n := a.top().nodeAt(a.top().cur); len(a.copySpans[n]) != 2 {
		t.Errorf("the line's new node has letters %q", a.copySpans[n])
	}
	ls, _ := screen(t, a)
	if i := rowOf(ls, "のどちらか"); i < 0 || !strings.Contains(ls[i], "amake と bmake i") {
		t.Errorf("the letters are gone after the rewrite:\n%s", plainLines(ls))
	}
}
