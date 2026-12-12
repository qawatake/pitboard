package page

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

// fakeRex stands in for the rex CLI and ps: no test runs either. The viewer
// is block V in window W1 of session S; blocks lists the other blocks (id,
// window, flavor), fg says each block's process JSON (missing: the call
// fails), status the program status JSON of every block, screen the HTML
// capture (the screen is its last 12 rows). typed collects what was sent
// (block, text) and keys the keys pressed.
type fakeRex struct {
	mu     sync.Mutex
	blocks [][3]string
	fg     map[string]string
	status string
	screen string
	psCmd  string
	down   bool // the rex CLI cannot reach Rex
	calls  [][]string
	typed  [][2]string
	keys   [][2]string
}

const rexClaudeFg = `{"foreground":{"pid":7,"name":"2.1.346","argv0":"claude","invoked_path":"/Users/u/.local/bin/claude"}}`
const rexShellFg = `{"foreground":{"pid":8,"name":"zsh","argv0":"-zsh","invoked_path":"/bin/zsh"}}`
const rexIdle = `{"records":[{"state":"idle","app":"claude-code","owner":{"pid":7}}]}`

func (f *fakeRex) run(ctx context.Context, name string, args ...string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, append([]string{name}, args...))
	if name == "ps" {
		return f.psCmd, nil
	}
	if name != "/bin/rex" {
		return "", errors.New("unexpected: " + name)
	}
	if len(args) == 0 || args[0] != "--autostart=false" {
		return "", errors.New("rex called without --autostart=false")
	}
	if f.down {
		return "", errors.New("exit status 1")
	}
	args = args[1:]
	flag := func(name string) string {
		if i := slices.Index(args, name); i >= 0 && i+1 < len(args) {
			return args[i+1]
		}
		return ""
	}
	switch {
	case args[0] == "block" && args[1] == "inspect":
		if args[2] != "block:V" {
			return "", errors.New("inspect of another block: " + args[2])
		}
		return `{"session_id":"session:S","block":{"block_id":"block:V","window_id":"window:W1"}}`, nil
	case args[0] == "block" && args[1] == "ls":
		if flag("-s") != "session:S" {
			return "", errors.New("ls of another session")
		}
		out := `{"blocks":[{"block_id":"block:V","flavor":"com.superlogical.terminal.shell","window_id":"window:W1"}`
		for _, b := range f.blocks {
			out += `,{"block_id":"` + b[0] + `","window_id":"` + b[1] + `","flavor":"` + b[2] + `"}`
		}
		return out + "]}", nil
	case args[0] == "block" && args[1] == "call":
		b := flag("-b")
		switch args[len(args)-1] {
		case "process":
			if fg, ok := f.fg[b]; ok {
				return fg, nil
			}
			return "", errors.New("no such block: " + b)
		case "program_status":
			return f.status, nil
		case "size":
			return `{"columns":59,"rows":12}`, nil
		}
	case args[0] == "capture":
		return f.screen, nil
	case args[0] == "send":
		f.typed = append(f.typed, [2]string{flag("-b"), args[len(args)-1]})
		return "", nil
	case args[0] == "send-key":
		f.keys = append(f.keys, [2]string{flag("-b"), args[len(args)-1]})
		return "", nil
	}
	return "", errors.New("unexpected rex " + strings.Join(args, " "))
}

func (f *fakeRex) target() SendTarget {
	return SendTarget{Command: "rex", Rex: Rex{Run: f.run, Program: "/bin/rex", Block: "block:V"}}
}

const term = "com.superlogical.terminal.shell"

// Lines of Claude Code's screen in Rex's HTML capture, after a real one.
const (
	rexRule    = `<div style="display: inline;color: rgb(138, 138, 138);">&#9472;&#9472;&#9472;&#9472;&#9472;&#9472;</div>`
	rexEarlier = `<div style="display: inline;color: rgb(102, 102, 102);background-color: rgb(240, 240, 240);">&#10095; </div><div style="display: inline;background-color: rgb(240, 240, 240);">an earlier message</div>`
	rexStatus  = `  <div style="display: inline;color: rgb(102, 102, 102);">[</div><div style="display: inline;color: var(--vt-palette-6);">max</div><div style="display: inline;color: rgb(102, 102, 102);">] ctx:89%</div>`
	rexInsert  = `  <div style="display: inline;color: rgb(102, 102, 102);">-- INSERT --</div> <div style="display: inline;color: rgb(150, 108, 30);">&#9205;&#9205; auto mode on</div>`
	rexNormal  = `  <div style="display: inline;color: rgb(150, 108, 30);">&#9205;&#9205; auto mode on</div>`
)

// rexScreen is an HTML capture of Claude Code: scrollback, then a screen
// of 12 rows whose input box line is "❯ " and input, with the lines after
// it (by default: the rule closing the box and the footer).
func rexScreen(input string, after ...string) string {
	if after == nil {
		after = []string{rexRule, rexStatus, rexInsert}
	}
	screen := []string{rexEarlier, "", `<div style="display: inline;color: rgb(102, 102, 102);">&#10043; Cogitated for 2s</div>`, "", rexRule, "&#10095;&#160;" + input}
	screen = append(screen, after...)
	for len(screen) < 12 {
		screen = append([]string{""}, screen...)
	}
	return `<div style="font-family: monospace; white-space: pre;">old scrollback` + "\n" + strings.Join(screen, "\n") + "</div>\n"
}

func TestRexSend(t *testing.T) {
	placeholder := `<div style="display: inline;opacity: 0.5;">Try &quot;edit &lt;filepath&gt; to&#8230;&quot;</div>`
	one := [][3]string{{"block:A", "window:W1", term}}
	claude := map[string]string{"block:A": rexClaudeFg}
	for _, c := range []struct {
		name   string
		blocks [][3]string
		fg     map[string]string
		status string
		screen string
		psCmd  string
		vim    bool
		want   string // empty: typed into block:A
	}{
		{"claude beside a shell", [][3]string{{"block:A", "window:W1", term}, {"block:B", "window:W1", term}},
			map[string]string{"block:A": rexClaudeFg, "block:B": rexShellFg}, rexIdle, rexScreen(placeholder), "", false, ""},
		{"empty input box", one, claude, rexIdle, rexScreen(""), "", false, ""},
		{"claude working", one, claude, `{"records":[{"state":"working","owner":{"pid":7}}]}`, rexScreen(""), "", false, ""},
		{"claude from npm", one, map[string]string{"block:A": `{"foreground":{"pid":9,"name":"node","argv0":"node"}}`},
			`{"records":[]}`, rexScreen(""), "node /usr/lib/node_modules/.bin/claude\n", false, ""},
		{"no argv0", one, map[string]string{"block:A": `{"foreground":{"pid":9,"name":"codex"}}`}, `{"records":[]}`, "", "", false, ""},
		{"codex, no input box check", one, map[string]string{"block:A": `{"foreground":{"pid":9,"name":"codex","argv0":"codex"}}`}, `{"records":[]}`, "", "", false, ""},
		{"other windows and blocks are not looked at", [][3]string{{"block:A", "window:W1", term}, {"block:X", "window:W2", term}, {"block:O", "window:W1", "com.superlogical.onboarding.onboarding"}},
			claude, rexIdle, rexScreen(""), "", false, ""},
		{"a block that cannot be read stops it", [][3]string{{"block:G", "window:W1", term}, {"block:A", "window:W1", term}},
			claude, rexIdle, rexScreen(""), "", false, "no such block: block:G"},
		{"no other block", nil, nil, rexIdle, "", "", false, "同じ Rex の窓にほかの端末がありません"},
		{"only a block that cannot be read", [][3]string{{"block:G", "window:W1", term}}, nil, rexIdle, "", "", false, "no such block: block:G"},
		{"only a shell", [][3]string{{"block:B", "window:W1", term}},
			map[string]string{"block:B": rexShellFg}, rexIdle, "", "", false, "AI がいません (動いているのは zsh)"},
		{"two agents", [][3]string{{"block:A", "window:W1", term}, {"block:B", "window:W1", term}},
			map[string]string{"block:A": rexClaudeFg, "block:B": rexClaudeFg}, rexIdle, "", "", false, "AI が 2 個あり"},
		{"dialog open", one, claude, `{"records":[{"state":"blocked","owner":{"pid":7}}]}`, rexScreen(""), "", false, "ダイアログ"},
		{"a blocked record of a program gone", one, claude, `{"records":[{"state":"blocked","owner":{"pid":3}},{"state":"blocked"},{"state":"idle","owner":{"pid":7}}]}`, rexScreen(""), "", false, ""},
		{"draft left", one, claude, rexIdle, rexScreen("half &amp; more"), "", false, "書きかけ (「half & more」)"},
		{"multi-line draft", one, claude, rexIdle, rexScreen("", "  second line", rexRule, rexStatus, rexInsert), "", false, "書きかけ (「second line」)"},
		{"bash mode", one, claude, rexIdle, strings.Replace(rexScreen(""), "&#10095;&#160;", "! ", 1), "", false, "入力欄が見当たりません"},
		{"a menu under the box", one, claude, rexIdle, rexScreen("", rexRule, "  › claude-opus-5-5", rexRule), "", false, "入力欄が見当たりません"},
		{"an input box only in the scrollback", one, claude, rexIdle, rexRule + "\n&#10095;&#160;\n" + rexRule + "\n" + strings.Repeat("  › a menu line\n", 12), "", false, "入力欄が見当たりません"},
		{"vim insert", one, claude, rexIdle, rexScreen(""), "", true, ""},
		{"vim normal", one, claude, rexIdle, rexScreen("", rexRule, rexStatus, rexNormal), "", true, "vim の NORMAL"},
		{"vim normal, INSERT in the scrollback", one, claude, rexIdle, rexInsert + "\n" + rexScreen("", rexRule, rexStatus, rexNormal), "", true, "vim の NORMAL"},
		{"no vim", one, claude, rexIdle, rexScreen("", rexRule, rexStatus, rexNormal), "", false, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := &fakeRex{blocks: c.blocks, fg: c.fg, status: c.status, screen: c.screen, psCmd: c.psCmd}
			r := f.target().Rex
			r.ClaudeVim = func() bool { return c.vim }
			err := r.send(context.Background(), "-hello")
			if c.want == "" {
				if err != nil || len(f.typed) != 1 || f.typed[0] != [2]string{"block:A", "-hello"} || len(f.keys) != 1 || f.keys[0] != [2]string{"block:A", "enter"} {
					t.Fatalf("err %v, typed %v, keys %v", err, f.typed, f.keys)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.want) || len(f.typed) != 0 || len(f.keys) != 0 {
				t.Fatalf("err %v (want %q), typed %v", err, c.want, f.typed)
			}
		})
	}
}

// The text goes after "--", so a message starting with "-" is not a flag.
func TestRexSendEndsFlags(t *testing.T) {
	f := &fakeRex{blocks: [][3]string{{"block:A", "window:W1", term}}, fg: map[string]string{"block:A": rexClaudeFg}, status: rexIdle, screen: rexScreen("")}
	if err := f.target().Rex.send(context.Background(), "-x"); err != nil {
		t.Fatal(err)
	}
	for _, c := range f.calls {
		if len(c) > 2 && c[2] == "send" {
			if !slices.Equal(c[len(c)-2:], []string{"--", "-x"}) {
				t.Fatalf("send call %v", c)
			}
		}
	}
}

// With too little time left after the checks, nothing is typed: the text
// must not go in without its Enter.
func TestRexSendNoTimeLeft(t *testing.T) {
	prev := rexTypeTime
	rexTypeTime = 1 << 62
	t.Cleanup(func() { rexTypeTime = prev })
	f := &fakeRex{blocks: [][3]string{{"block:A", "window:W1", term}}, fg: map[string]string{"block:A": rexClaudeFg}, status: rexIdle, screen: rexScreen("")}
	ctx, cancel := context.WithTimeout(context.Background(), SendTimeout)
	defer cancel()
	if err := f.target().Rex.send(ctx, "hello"); err == nil || len(f.typed) != 0 {
		t.Fatalf("err %v, typed %v", err, f.typed)
	}
}

func TestRexSendSetup(t *testing.T) {
	for _, c := range []struct {
		name string
		rex  Rex
		want string
	}{
		{"no rex", Rex{Run: (&fakeRex{}).run, Block: "block:V"}, "rex (Rex の CLI) が見つかりません"},
		{"not in Rex", Rex{Run: (&fakeRex{}).run, Program: "/bin/rex"}, "Rex の中で動いていません"},
		{"Rex unreachable", Rex{Run: (&fakeRex{down: true}).run, Program: "/bin/rex", Block: "block:V"}, "Remote Control が on"},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := c.rex.send(context.Background(), "hello")
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err %v, want %q", err, c.want)
			}
		})
	}
}

func TestAdapterNameRex(t *testing.T) {
	if AdapterName(" Rex ") != "rex" {
		t.Fatal(AdapterName(" Rex "))
	}
}

// A draft while the AI is out of a turn, with no waiter, leaves the send
// unsent: the person clears it and presses s again, which then types it.
func TestRexSendNotNowStaysUnsent(t *testing.T) {
	f := &fakeRex{blocks: [][3]string{{"block:A", "window:W1", term}}, fg: map[string]string{"block:A": rexClaudeFg}, status: rexIdle, screen: rexScreen("draft")}
	b, msg := sendWith(t, f.target())
	if msg != "送っていません。\nAI の入力欄に書きかけ (「draft」) があります。送るか消してから、もう一度 s" || len(f.typed) != 0 {
		t.Fatalf("msg %q, typed %v", msg, f.typed)
	}
	if b.Unsent == 0 {
		t.Fatal("the send was recorded")
	}
	f.screen = rexScreen("")
	if msg, err := b.Send(nil); err != nil || msg != "送りました" || len(f.typed) != 1 {
		t.Fatalf("again: msg %q, err %v, typed %v", msg, err, f.typed)
	}
	if b.Unsent != 0 {
		t.Fatal("still unsent after typing")
	}
}

// While the AI works (its next hook may deliver) or waits in a dialog, the
// send is recorded as when typing fails.
func TestRexSendNotNowInATurnIsRecorded(t *testing.T) {
	for _, c := range []struct{ name, status, screen string }{
		{"working with a draft", `{"records":[{"state":"working","owner":{"pid":7}}]}`, rexScreen("draft")},
		{"no state with a draft", `{"records":[]}`, rexScreen("draft")},
		{"dialog", `{"records":[{"state":"blocked","owner":{"pid":7}}]}`, rexScreen("")},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := &fakeRex{blocks: [][3]string{{"block:A", "window:W1", term}}, fg: map[string]string{"block:A": rexClaudeFg}, status: c.status, screen: c.screen}
			b, msg := sendWith(t, f.target())
			if !strings.HasPrefix(msg, "送りました。ただ AI を起こせなかったので") || len(f.typed) != 0 {
				t.Fatalf("msg %q, typed %v", msg, f.typed)
			}
			if b.Unsent != 0 {
				t.Fatal("not recorded")
			}
		})
	}
}

// With a waiter (the Stop hook or 'wait'), a draft does not hold the send
// back: it is recorded, and the waiter delivers it.
func TestRexSendNotNowWithAWaiter(t *testing.T) {
	f := &fakeRex{blocks: [][3]string{{"block:A", "window:W1", term}}, fg: map[string]string{"block:A": rexClaudeFg}, status: rexIdle, screen: rexScreen("draft")}
	UseSendTarget(t, f.target())
	b := open(t, src)
	impl := find(b.Page(false).Things, "impl")
	if _, err := b.Comment(impl.Target, "実装する", "まだ？"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(b.Store.Dir, "waiting"), []byte(fmt.Sprint(os.Getpid())), 0o644); err != nil {
		t.Fatal(err)
	}
	msg, err := b.Send(nil)
	if err != nil || msg != "送りました。打ち込めなかったので、待っている AI に届けます。\nAI の入力欄に書きかけ (「draft」) があります" || len(f.typed) != 0 {
		t.Fatalf("msg %q, err %v, typed %v", msg, err, f.typed)
	}
	if lines, _ := b.Store.Changes(); len(lines) != 1 {
		t.Fatalf("not left for the waiter: %q", lines)
	}
}

// Rex's rex comes before another rex on PATH.
func TestRexProgramPrefersRexBinDir(t *testing.T) {
	dir, path := t.TempDir(), t.TempDir()
	for _, d := range []string{dir, path} {
		if err := os.WriteFile(filepath.Join(d, "rex"), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("REX_BIN_DIR", dir)
	t.Setenv("PATH", path)
	if got := rexProgram(); got != filepath.Join(dir, "rex") {
		t.Fatalf("got %q", got)
	}
	t.Setenv("REX_BIN_DIR", "")
	if got := rexProgram(); got != filepath.Join(path, "rex") {
		t.Fatalf("without REX_BIN_DIR: got %q", got)
	}
}

// A real capture of Claude Code in Rex (trimmed): its first line opens the
// wrapper div, its last closes it.
func TestClaudeBoxRealCapture(t *testing.T) {
	capture := `<div style="font-family: monospace; white-space: pre;"><div style="display: inline;color: rgb(215, 119, 87);"> &#9616;</div>
` + rexEarlier + `

<div style="display: inline;color: rgb(102, 102, 102);">&#10043; Cogitated for 2s &#183; done 3:54 PM</div>

` + rexRule + `
&#10095;&#160;
` + rexRule + `
` + rexStatus + `
` + rexInsert + `</div>
`
	in, ok := claudeBox(screenOf(capture, 9))
	if !ok || in.draft != "" || !strings.Contains(in.footer, claudeInsert) {
		t.Fatalf("got %+v %v", in, ok)
	}
}
