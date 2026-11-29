package e2e_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const linkReport = `<Title>Door</Title>
<Section title="読むもの">
  <Item id="a" state="todo">前の項目</Item>
  <Door id="p" path="docs/spec/SPEC.md">仕様</Door>
  <Door id="u" url="https://example.com/owner/repo/pull/12345/files/and/more">プルリクエスト</Door>
  <Door id="m" url="myapp://some/place">アプリの場所</Door>
  <Item id="b" state="todo">後の項目</Item>
</Section>
`

// body is the screen without the cursor's column and the hint line: what
// must not move when the cursor does.
func body(v *viewer) []string {
	ls := v.Lines()
	out := make([]string, 0, len(ls))
	for _, l := range ls[:len(ls)-1] {
		if strings.HasPrefix(l, ">") {
			l = " " + l[1:]
		}
		out = append(out, l)
	}
	return out
}

// SPEC.md "行き先": a Door is one line wherever the cursor is; where it goes
// leads the hint line (the path as written; the URL shortened in the
// middle, underlined, and a hyperlink to all of it).
func TestDoorDestinationOnTheHintLine(t *testing.T) {
	t.Parallel()
	v, _ := open(t, linkReport, 60, 16, "前の項目")
	v.WaitCursorOn("前の項目")
	before := body(v)
	if strings.Contains(v.Bottom(), "docs/") {
		t.Errorf("a destination off a Door: %q", v.Bottom())
	}

	v.MoveTo("仕様")
	v.WaitBottom("docs/spec/SPEC.md")
	if !strings.HasPrefix(strings.TrimSpace(v.Bottom()), "docs/spec/SPEC.md") {
		t.Errorf("the path does not lead the hint line: %q", v.Bottom())
	}
	if r, c := v.Find("docs/spec/SPEC.md"); v.AttrAt(r, c).ul || !v.AttrAt(r, c).dim {
		t.Errorf("the path: %+v, want faint, not underlined", v.AttrAt(r, c))
	}
	if got := body(v); strings.Join(got, "\n") != strings.Join(before, "\n") {
		t.Errorf("the report moved with the cursor:\n%s\nwas\n%s", strings.Join(got, "\n"), strings.Join(before, "\n"))
	}

	v.MoveTo("プルリクエスト")
	v.WaitBottom("…")
	b := strings.TrimSpace(v.Bottom())
	if !strings.HasPrefix(b, "example.com/") || strings.Contains(b, "https://") || !strings.Contains(b, "/more") {
		t.Errorf("the URL is not shortened in the middle: %q", b)
	}
	if r, c := v.Find("example.com/"); r != 15 || !v.AttrAt(r, c).ul {
		t.Errorf("the URL on the hint line is not underlined (row %d)", r)
	}
	if n := strings.Count(v.Raw(), "\x1b]8;;https://example.com/owner/repo/pull/12345/files/and/more\x1b\\"); n < 2 {
		t.Errorf("the shortened URL is not a hyperlink to all of it")
	}
	if got := body(v); strings.Join(got, "\n") != strings.Join(before, "\n") {
		t.Errorf("the report moved with the cursor:\n%s", strings.Join(got, "\n"))
	}
	v.MoveTo("後の項目")
	v.Until("no destination", func() bool { return !strings.Contains(v.Bottom(), "example.com") })
}

// SPEC.md "Door の url": g and the digit hand a Door's URL to the OS's open
// command (one argument, no shell); a path's Door has no digit; enter
// opens nothing.
func TestDoorOpensWithGAndItsDigit(t *testing.T) {
	t.Parallel()
	s := newSandbox(t)
	bin := filepath.Join(s.home, "fakebin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	opened := filepath.Join(s.home, "opened")
	for _, name := range []string{"open", "xdg-open"} {
		writeFile(t, filepath.Join(bin, name), "#!/bin/sh\nprintf '%s\\n' \"$#\" \"$@\" >> "+opened+"\n")
		if err := os.Chmod(filepath.Join(bin, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	s.env["PATH"] = bin + ":" + s.env["PATH"]
	ss := s.session("abcdef12345")
	ss.write(linkReport)
	v := ss.view(80, 20)
	v.WaitFor("アプリの場所")
	read := func() string {
		b, _ := os.ReadFile(opened)
		return string(b)
	}

	v.MoveTo("アプリの場所")
	v.WaitBottom("myapp://some/place")
	v.Keys("enter")
	time.Sleep(200 * time.Millisecond)
	if got := read(); got != "" {
		t.Errorf("enter opened %q", got)
	}
	v.Keys("g")
	v.WaitBottom("1 ↗ アプリの場所")
	v.Keys("1")
	v.Until("myapp://some/place opened", func() bool { return read() == "1\nmyapp://some/place\n" })
	v.WaitCursorOn("アプリの場所") // nothing moved

	v.MoveTo("仕様")
	v.WaitBottom("docs/spec/SPEC.md")
	if strings.Contains(v.Bottom(), "g 1") {
		t.Errorf("a path's Door offers g 1: %q", v.Bottom())
	}
}

const inlineLinkReport = `<Title>文中のリンク</Title>
<Section title="読むもの">
  <Item id="a" state="todo">前の項目</Item>
  <Item id="one" state="todo">[プルリクエスト](https://example.com/owner/repo/pull/12345/files/and/more) を見る</Item>
  <Item id="two" state="todo">二つ
    [設計](https://example.com/design) と [アプリ](myapp://some/place)
  </Item>
</Section>
`

// SPEC.md "リンク": [title](url) is drawn as a Door's URL
// (underlined, a hyperlink); one on the line puts its URL at the left of
// the hint line, two or more only how many, and g lists their URLs; the
// digit hands the URL to the OS's open command, nothing moving.
func TestInlineLinkOpensWithGAndItsDigit(t *testing.T) {
	t.Parallel()
	s := newSandbox(t)
	bin := filepath.Join(s.home, "fakebin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	opened := filepath.Join(s.home, "opened")
	for _, name := range []string{"open", "xdg-open"} {
		writeFile(t, filepath.Join(bin, name), "#!/bin/sh\nprintf '%s\\n' \"$#\" \"$@\" >> "+opened+"\n")
		if err := os.Chmod(filepath.Join(bin, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	s.env["PATH"] = bin + ":" + s.env["PATH"]
	ss := s.session("abcdef12345")
	ss.write(inlineLinkReport)
	v := ss.view(80, 20)
	v.WaitFor("二つ")
	read := func() string {
		b, _ := os.ReadFile(opened)
		return string(b)
	}
	v.MoveTo("前の項目")
	before := body(v)

	if r, c := v.Find("プルリクエスト"); r < 0 || !v.AttrAt(r, c).ul {
		t.Errorf("the link is not underlined (row %d)", r)
	}
	if !strings.Contains(v.Raw(), "\x1b]8;;https://example.com/owner/repo/pull/12345/files/and/more\x1b\\") {
		t.Errorf("the link is not a hyperlink")
	}
	v.MoveTo("を見る")
	v.WaitBottom("example.com/")
	if b := strings.TrimSpace(v.Bottom()); !strings.HasPrefix(b, "example.com/") {
		t.Errorf("the URL does not lead the hint line: %q", b)
	}
	if got := body(v); strings.Join(got, "\n") != strings.Join(before, "\n") {
		t.Errorf("the report moved with the cursor:\n%s\nwas\n%s", strings.Join(got, "\n"), strings.Join(before, "\n"))
	}
	v.Keys("g")
	v.WaitFor("1 ↗ example.com")
	v.Keys("1")
	v.Until("the URL opened", func() bool {
		return read() == "1\nhttps://example.com/owner/repo/pull/12345/files/and/more\n"
	})
	v.WaitCursorOn("を見る")

	v.MoveTo("二つ")
	v.WaitBottom("g で 2 つのリンク")
	v.Keys("g")
	v.WaitFor("2 ↗ myapp://some/place")
	v.Keys("2")
	v.Until("the app's URL opened", func() bool {
		return strings.HasSuffix(read(), "1\nmyapp://some/place\n")
	})
	v.WaitCursorOn("二つ")
}

// The form people meet: an Item whose title holds an app's link, as
// [text](myapp://…) and bare. g numbers both, each digit hands its URL to
// the OS's open command, and both are OSC 8 hyperlinks.
func TestAppLinkInAnItemTitleOpens(t *testing.T) {
	t.Parallel()
	s := newSandbox(t)
	bin := filepath.Join(s.home, "fakebin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	opened := filepath.Join(s.home, "opened")
	for _, name := range []string{"open", "xdg-open"} {
		writeFile(t, filepath.Join(bin, name), "#!/bin/sh\nprintf '%s\\n' \"$#\" \"$@\" >> "+opened+"\n")
		if err := os.Chmod(filepath.Join(bin, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	s.env["PATH"] = bin + ":" + s.env["PATH"]
	ss := s.session("abcdef12345")
	ss.write("<Title>題</Title>\n<Section title=\"s\">\n  <Item id=\"t\">[アプリで開く](myapp://some/place) か myapp://bare/place\n    中身\n  </Item>\n</Section>\n")
	v := ss.view(80, 20)
	v.WaitFor("アプリで開く")
	read := func() string {
		b, _ := os.ReadFile(opened)
		return string(b)
	}
	for _, u := range []string{"myapp://some/place", "myapp://bare/place"} {
		if !strings.Contains(v.Raw(), "\x1b]8;;"+u+"\x1b\\") {
			t.Errorf("no OSC 8 to %s", u)
		}
	}
	if r, c := v.Find("アプリで開く"); r < 0 || !v.AttrAt(r, c).ul {
		t.Errorf("the link is not underlined (row %d)", r)
	}
	v.MoveTo("アプリで開く")
	v.WaitBottom("g で 2 つのリンク")
	v.Keys("g")
	v.WaitFor("1アプリで開く")
	v.WaitFor("2myapp://bare/place")
	v.Keys("1")
	v.Until("the [text](url) opened", func() bool { return read() == "1\nmyapp://some/place\n" })
	v.Keys("g")
	v.WaitFor("2 ↗ myapp://bare/place")
	v.Keys("2")
	v.Until("the bare URL opened", func() bool { return read() == "1\nmyapp://some/place\n1\nmyapp://bare/place\n" })
	v.WaitCursorOn("アプリで開く")
}

// The same URL twice in an Item title that wraps, as [text](url) and
// bare: g gives them 1 and 2 (numbered on through the wrap), and either
// digit hands that URL to the OS's open command.
func TestSameURLTwiceGetsTwoDigits(t *testing.T) {
	t.Parallel()
	s := newSandbox(t)
	bin := filepath.Join(s.home, "fakebin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	opened := filepath.Join(s.home, "opened")
	for _, name := range []string{"open", "xdg-open"} {
		writeFile(t, filepath.Join(bin, name), "#!/bin/sh\nprintf '%s\\n' \"$#\" \"$@\" >> "+opened+"\n")
		if err := os.Chmod(filepath.Join(bin, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	s.env["PATH"] = bin + ":" + s.env["PATH"]
	ss := s.session("abcdef12345")
	ss.write("<Title>題</Title>\n<Section title=\"s\">\n  <Item id=\"t\">[アプリで開く](myapp://x) とても長い題がここに続いて、画面の幅では一行に入りきらずに折り返すので、二つ目は下の段に来る。同じ所 myapp://x\n    中身\n  </Item>\n</Section>\n")
	v := ss.view(60, 20)
	v.WaitFor("アプリで開く")
	read := func() string {
		b, _ := os.ReadFile(opened)
		return string(b)
	}
	v.MoveTo("アプリで開く")
	v.WaitBottom("g で 2 つのリンク")
	v.Keys("g")
	v.WaitFor("1アプリで開く")
	v.WaitFor("2myapp://x")
	if r1, _ := v.Find("1アプリで開く"); func() bool { r2, _ := v.Find("2myapp://x"); return r2 <= r1 }() {
		t.Errorf("the second link is not on a lower line:\n%s", strings.Join(v.Lines(), "\n"))
	}
	v.Keys("2")
	v.Until("2 opened the URL", func() bool { return read() == "1\nmyapp://x\n" })
	v.Keys("g")
	v.WaitFor("1 ↗ myapp://x")
	v.Keys("1")
	v.Until("1 opened the URL", func() bool { return read() == "1\nmyapp://x\n1\nmyapp://x\n" })
}

// With the cursor on a nested line of an open Item's contents
// ("- 飛ぶ: myapp://tab/x"), g numbers the Item's links there too, and the
// digit hands that URL to the OS's open command.
func TestGOnAContentLineOpensItsLink(t *testing.T) {
	t.Parallel()
	s := newSandbox(t)
	bin := filepath.Join(s.home, "fakebin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	opened := filepath.Join(s.home, "opened")
	for _, name := range []string{"open", "xdg-open"} {
		writeFile(t, filepath.Join(bin, name), "#!/bin/sh\nprintf '%s\\n' \"$#\" \"$@\" >> "+opened+"\n")
		if err := os.Chmod(filepath.Join(bin, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	s.env["PATH"] = bin + ":" + s.env["PATH"]
	ss := s.session("abcdef12345")
	ss.write("<Title>題</Title>\n<Section title=\"s\">\n  <Item id=\"t\" state=\"doing\" look=\"y\">作業 [PR](https://example.com/pr)\n    - 一つ目\n      - 飛ぶ: myapp://tab/x\n  </Item>\n</Section>\n")
	v := ss.view(80, 20)
	v.WaitFor("作業")
	read := func() string {
		b, _ := os.ReadFile(opened)
		return string(b)
	}
	v.MoveTo("作業")
	v.Keys("enter")
	v.WaitFor("飛ぶ")
	v.MoveTo("飛ぶ")
	v.WaitBottom("myapp://tab/x")
	v.Keys("g")
	v.WaitFor("2myapp://tab/x")
	v.WaitFor("1PR")
	v.Keys("2")
	v.Until("the URL opened", func() bool { return read() == "1\nmyapp://tab/x\n" })
	v.WaitCursorOn("飛ぶ")
}
