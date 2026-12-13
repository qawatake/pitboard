package viewer

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestQuotePath(t *testing.T) {
	for in, want := range map[string]string{
		"/Users/a/movie.mov":         "/Users/a/movie.mov",
		"/Users/a/My Movie.mov":      "'/Users/a/My Movie.mov'",
		"/Users/a/画面 収録.mov":         "'/Users/a/画面 収録.mov'",
		"/Users/a/全角　空白.mov":         "'/Users/a/全角　空白.mov'",
		"/Users/a/it's.mov":          `'/Users/a/it'\''s.mov'`,
		"/Users/a/(1).mov":           "'/Users/a/(1).mov'",
		"/Users/a/日本語のファイル.mov":      "/Users/a/日本語のファイル.mov",
		"/Users/a/a-b_c.d/e,f@g.mp4": "/Users/a/a-b_c.d/e,f@g.mp4",
	} {
		if got := quotePath(in); got != want {
			t.Errorf("quotePath(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPickFile(t *testing.T) {
	st := testStore(t)
	a := testApp(t, st)
	prev := pickFiles
	t.Cleanup(func() { pickFiles = prev })
	var picked []string
	var pickErr error
	calls := 0
	pickFiles = func(context.Context) ([]string, error) { calls++; return picked, pickErr }

	a.handle(key{r: 'm'})
	for _, r := range "見てab" {
		a.handle(key{r: r})
	}
	a.handle(key{name: "left"})

	// While the chooser is open, the viewer says so; keys pressed
	// meanwhile are dropped.
	pickFiles = func(context.Context) ([]string, error) {
		calls++
		if !strings.Contains(plainLines(a.bottom()), "ファイルを選ぶ画面を開いています") {
			t.Errorf("not said while open: %q", a.msg)
		}
		return picked, pickErr
	}
	before := time.Now()

	// Cancelled: nothing goes in, nothing is said.
	a.handle(key{name: "ctrl+o"})
	if calls != 1 || a.in.ed.String() != "見てab" || a.msg != "" {
		t.Errorf("cancelled: %d %q %q", calls, a.in.ed.String(), a.msg)
	}
	if !a.dropBefore.After(before) {
		t.Errorf("keys pressed while open are not dropped: %v", a.dropBefore)
	}

	// Between two letters: set apart from both by spaces, the cursor after it.
	picked = []string{"/v/a.mov", "/v/My Movie.mov"}
	a.handle(key{name: "ctrl+o"})
	want := "見てa /v/a.mov '/v/My Movie.mov' b"
	if a.in.ed.String() != want {
		t.Errorf("inserted: %q, want %q", a.in.ed.String(), want)
	}
	a.handle(key{r: 'X'})
	if a.in.ed.String() != "見てa /v/a.mov '/v/My Movie.mov' Xb" {
		t.Errorf("cursor: %q", a.in.ed.String())
	}

	// After a space and at the end: no extra space.
	a.in.ed = newEdit("see ")
	picked = []string{"/v/b.mp4"}
	a.handle(key{name: "ctrl+o"})
	if a.in.ed.String() != "see /v/b.mp4" {
		t.Errorf("after a space: %q", a.in.ed.String())
	}

	// No chooser (not macOS): said, nothing goes in.
	pickErr = errNoPicker
	a.in.ed = newEdit("x")
	a.handle(key{name: "ctrl+o"})
	if a.in.ed.String() != "x" || a.msg != errNoPicker.Error() {
		t.Errorf("no picker: %q %q", a.in.ed.String(), a.msg)
	}
	pickErr = errors.New("boom")
	a.handle(key{name: "ctrl+o"})
	if a.in == nil || a.msg != "boom" {
		t.Errorf("error: %q", a.msg)
	}
}

// ctrl+o comes from the terminal as byte 15 and as CSI u.
func TestCtrlOKey(t *testing.T) {
	for _, in := range []string{"\x0f", "\x1b[111;5u"} {
		ks, _ := decodeKeys([]byte(in), new(bool))
		if len(ks) != 1 || ks[0].name != "ctrl+o" {
			t.Errorf("%q: %+v", in, ks)
		}
	}
}
