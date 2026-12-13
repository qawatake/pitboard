package viewer

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/qawatake/pitboard/internal/board"
	"github.com/qawatake/pitboard/internal/page"
)

// findApp is a viewer on the comments screen with four comments: on the
// hook line, on no line (two), and one the AI finished, writing three
// lines.
func findApp(t *testing.T) (*app, *board.Store, map[string]int) {
	t.Helper()
	st := testStore(t)
	ns := map[string]int{}
	for _, c := range []struct{ name, id, title, text string }{
		{"hook", "hook", "hook を入れるか決める", "Stop でいい？"},
		{"aqua", "", "", "aqua はどうしているか"},
		{"color", "", "", "画面の色は後で"},
		{"done", "", "", "SKILL の置き場所"},
	} {
		e, _ := st.Append(board.Event{Op: "thought", ID: c.id, Title: c.title, Text: c.text})
		ns[c.name] = e.N
	}
	sendAll(st)
	st.Changes()
	st.SettleAll([]board.Settlement{{N: ns["done"], State: "done", Text: "決めた\n理由は二つ\nSKILL.md にとても長い説明の一行を足しておいたので、そこを見てください。ここに当たる語"}})
	a := testApp(t, st)
	a.loadEvents()
	a.handle(key{r: 'l'})
	a.render()
	return a, st, ns
}

func typeKeys(a *app, s string) {
	for _, r := range s {
		a.handle(key{r: r})
		a.render()
	}
}

// / opens the field on the bottom line; what is typed narrows the list as
// it is typed; enter keeps it narrowed; esc shows every comment again
// (the cursor staying), and esc again goes to the report.
func TestFindNarrows(t *testing.T) {
	a, _, ns := findApp(t)
	// Two comments or more: / 探す in the hints.
	if s := hintLine(a); !strings.Contains(s, "/ 探す") {
		t.Errorf("hints %q", s)
	}
	a.handle(key{r: '/'})
	a.render()
	if a.finding == nil {
		t.Fatal("/ did not open the field")
	}
	ls, raw := screen(t, a)
	if last := strings.TrimSpace(strings.Split(ls[len(ls)-1], "\x1b")[0]); last != "/" {
		t.Errorf("the field: %q", last)
	}
	typeKeys(a, "Ａqua") // full-width A, typed as it is: the same letter
	if string(a.finding.ed.text) != "Ａqua" || a.find != "Ａqua" {
		t.Fatalf("typed %q, find %q", string(a.finding.ed.text), a.find)
	}
	ls, raw = screen(t, a)
	s := strings.Join(ls, "\n")
	if !strings.Contains(s, "aqua はどうしているか") || strings.Contains(s, "Stop でいい") || strings.Contains(s, "─ 済んだもの ─") {
		t.Errorf("narrowed:\n%s", s)
	}
	// The terminal's own cursor where the next letter goes.
	if want := fmt.Sprintf("\x1b[%d;%dH\x1b[?25h", a.t.h, lgutter+markW+width("/ Ａqua")+1); !strings.HasSuffix(raw, want) {
		t.Errorf("cursor: %q", raw[max(len(raw)-30, 0):])
	}
	// The words, bold and underlined (no color added).
	if !strings.Contains(raw, bold+ul+"a") {
		t.Errorf("no mark on the words:\n%q", raw)
	}
	if a.lcur != ns["aqua"] {
		t.Errorf("cursor on %d, want the one found", a.lcur)
	}
	a.handle(key{name: "enter"})
	a.render()
	if a.finding != nil || a.find != "Ａqua" {
		t.Fatalf("enter: field %v find %q", a.finding, a.find)
	}
	if s := hintLine(a); !strings.HasPrefix(strings.TrimSpace(s), "/ Ａqua  esc 解除  enter 開く") || strings.Contains(s, "/ 探す") {
		t.Errorf("narrowed hints %q", s)
	}
	// Narrow: the words and esc 解除 stay to the end.
	a.t.w = 34
	if s := hintLine(a); !strings.Contains(s, "/ Ａqua  esc 解除") {
		t.Errorf("narrow hints %q", s)
	}
	a.t.w = 80
	// j k move among those found.
	typeKeys(a, "jk")
	if a.lcur != ns["aqua"] {
		t.Errorf("j k: on %d", a.lcur)
	}
	// esc: every comment again, the cursor where it is.
	a.handle(key{name: "esc"})
	a.render()
	if a.find != "" || a.view != viewComments || a.lcur != ns["aqua"] || !strings.Contains(listText(a), "Stop でいい") {
		t.Errorf("esc: find %q view %d cur %d", a.find, a.view, a.lcur)
	}
	a.handle(key{name: "esc"})
	if a.view != viewReport {
		t.Error("esc again did not go to the report")
	}
}

// esc in the field gives it up: every comment, the cursor back where it
// was before /. backspace on an empty field does the same.
func TestFindGivenUp(t *testing.T) {
	a, _, ns := findApp(t)
	before := a.lcur
	a.handle(key{r: '/'})
	typeKeys(a, "hook")
	if a.lcur != ns["hook"] {
		t.Fatalf("cursor %d", a.lcur)
	}
	a.handle(key{name: "esc"})
	a.render()
	if a.finding != nil || a.find != "" || a.lcur != before || a.view != viewComments {
		t.Errorf("esc: field %v find %q cur %d (was %d)", a.finding, a.find, a.lcur, before)
	}
	a.handle(key{r: '/'})
	typeKeys(a, "ho")
	a.handle(key{name: "backspace"})
	a.handle(key{name: "backspace"})
	if a.finding == nil || a.find != "" {
		t.Fatalf("backspace: field %v find %q", a.finding, a.find)
	}
	a.handle(key{name: "backspace"}) // on the empty field
	if a.finding != nil || a.lcur != before {
		t.Errorf("backspace on empty: field %v cur %d", a.finding, a.lcur)
	}
}

// / works on both screens; ・ (/ with a Japanese input method
// on) and ／ are / outside the field; in it, they are letters.
func TestFindKeys(t *testing.T) {
	a, _, _ := findApp(t)
	a.handle(key{r: 'l'}) // the report
	a.handle(key{r: '/'})
	if a.finding == nil {
		t.Fatal("/ on the report did not open the field")
	}
	a.handle(key{name: "esc"})
	a.handle(key{r: 'l'})
	for _, r := range []rune{'・', '／'} {
		a.handle(key{r: r})
		if a.finding == nil {
			t.Fatalf("%c did not open the field", r)
		}
		a.handle(key{r: r})
		a.handle(key{r: 'ｊ'})
		if got := string(a.finding.ed.text); got != string(r)+"ｊ" {
			t.Errorf("in the field: %q", got)
		}
		a.handle(key{name: "esc"})
	}
	// ctrl+n ctrl+p move the cursor in the field (keys that do not go
	// through the input method).
	a.handle(key{r: '/'})
	typeKeys(a, "で")
	ts := a.listed()
	if len(ts) < 2 {
		t.Fatalf("found %d", len(ts))
	}
	a.handle(key{name: "ctrl+n"})
	if a.lcur != ts[1].N || a.finding == nil {
		t.Errorf("ctrl+n: on %d, want %d", a.lcur, ts[1].N)
	}
	a.handle(key{name: "ctrl+p"})
	if a.lcur != ts[0].N {
		t.Errorf("ctrl+p: on %d", a.lcur)
	}
	// ? and u are letters there.
	typeKeys(a, "?u")
	if a.help || a.find != "で?u" {
		t.Errorf("? u in the field: help %v find %q", a.help, a.find)
	}
}

// Nothing found: said faintly. The rule comes only with a finished one
// found. A word only in what the AI wrote past its first line brings that
// line in place of the first.
func TestFindShows(t *testing.T) {
	a, _, ns := findApp(t)
	a.handle(key{r: '/'})
	typeKeys(a, "zzz")
	if s := listText(a); !strings.Contains(s, page.MsgNoFound) {
		t.Errorf("none found:\n%s", s)
	}
	for range 3 {
		a.handle(key{name: "backspace"})
	}
	typeKeys(a, "当たる")
	a.render()
	s := listText(a)
	if !strings.Contains(s, "─ 済んだもの ─") || !strings.Contains(s, "SKILL の置き場所") || strings.Count(s, "←")+strings.Count(s, "(宛先なし)") != 1 {
		t.Errorf("a finished one:\n%s", s)
	}
	// The line that holds the word, its head cut so the word is seen.
	if !strings.Contains(s, "対応済: …") && !strings.Contains(s, "対応: …") {
		t.Errorf("not the line found:\n%s", s)
	}
	if !strings.Contains(s, "当たる語") || strings.Contains(s, "決めた") {
		t.Errorf("the word is not seen:\n%s", s)
	}
	if a.lcur != ns["done"] {
		t.Errorf("cursor %d", a.lcur)
	}
	// Opened, the whole of it, marked.
	a.handle(key{name: "enter"}) // keeps the search
	a.handle(key{name: "enter"}) // opens the comment
	a.render()
	if s := listText(a); !strings.Contains(s, "決めた") || !strings.Contains(s, "理由は二つ") {
		t.Errorf("opened:\n%s", s)
	}
}

// The search stays while the viewer runs: back on the report and on the
// comments again, the same. A comment taken back with x leaves it
// narrowed, even to none. A comment added that has the words shows up.
func TestFindStays(t *testing.T) {
	a, st, _ := findApp(t)
	a.handle(key{r: '/'})
	typeKeys(a, "aqua")
	a.handle(key{name: "enter"})
	a.handle(key{r: 'l'})
	a.render()
	a.handle(key{r: 'l'})
	a.render()
	if a.find != "aqua" || len(a.listed()) != 1 {
		t.Fatalf("back: find %q, %d listed", a.find, len(a.listed()))
	}
	e, _ := st.Append(board.Event{Op: "thought", Text: "AQUA もう一つ"})
	a.loadEvents()
	a.render()
	if ts := a.listed(); len(ts) != 2 || ts[0].N != e.N {
		t.Errorf("a new one: %d listed", len(ts))
	}
	for i := range 2 {
		a.handle(key{r: 'x'})
		a.render()
		wait(t, settleDelay*time.Duration(2+i))
	}
	if a.find != "aqua" || !strings.Contains(listText(a), page.MsgNoFound) {
		t.Errorf("x: find %q\n%s", a.find, listText(a))
	}
}

// $PITBOARD_IME_OFF runs when the field closes (enter, esc), as when the
// editor does.
func TestFindIMEOff(t *testing.T) {
	count := imeCount(t, true)
	a, _, _ := findApp(t)
	a.handle(key{r: '/'})
	typeKeys(a, "あ")
	if n := count(); n != 0 {
		t.Fatalf("while typing: %d", n)
	}
	a.handle(key{name: "enter"})
	if n := count(); n != 1 {
		t.Fatalf("enter: %d", n)
	}
	a.handle(key{r: '/'})
	a.handle(key{name: "esc"})
	if n := count(); n != 2 {
		t.Fatalf("esc: %d", n)
	}
}
