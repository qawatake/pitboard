package viewer

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"os"
	"strings"
	"testing"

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

// No code: y says so and copies nothing; a failing command is said.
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
	if a.msg != page.MsgCopyFailed+"exit status 1" {
		t.Errorf("msg %q", a.msg)
	}
}

// A shell Code block is drawn in colored runs (page.CodeLines); y copies
// it as written (n.Code): no escapes, tabs and quotes as they are.
func TestCopyShellBlockAsWritten(t *testing.T) {
	st := testStore(t)
	src := "<Title>題</Title>\n<Item id=\"sh\">流す\n  <Code lang=\"sh\">\n  # build it\n  if [ -n \"$X\" ]; then\n  \techo 'hi' | grep -v x\n  fi\n  </Code>\n</Item>\n"
	os.WriteFile(st.ReportPath(), []byte(src), 0o644)
	a := testApp(t, st)
	pv := a.top()
	pv.cur = "sh"
	pv.open["sh"] = true
	a.render()
	got, _ := copied(t, a)
	ls, _ := screen(t, a)
	if all := strings.Join(ls, "\n"); !strings.Contains(all, "echo") || !strings.Contains(all, "\x1b[") {
		t.Fatalf("the block is not drawn colored:\n%s", all)
	}
	a.handle(key{r: 'y'})
	want := "# build it\nif [ -n \"$X\" ]; then\n\techo 'hi' | grep -v x\nfi"
	if len(*got) != 1 || (*got)[0] != want {
		t.Errorf("copied %q, want %q", *got, want)
	}
}
