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
// window, flavor), fg says each block's process JSON, status the program
// status JSON of every block, screen the HTML capture. typed collects what
// was sent (block, text) and keys the keys pressed.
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
const rexIdle = `{"records":[{"state":"idle","app":"claude-code"}]}`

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
			return "", errors.New("process of a block that is not a terminal: " + b)
		case "program_status":
			return f.status, nil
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

// rexScreen is an HTML capture of Claude Code with input as the input box
// line after "❯ ".
func rexScreen(input string) string {
	rule := `<div style="display: inline;color: rgb(138, 138, 138);">&#9472;&#9472;&#9472;&#9472;&#9472;</div>`
	return "<pre>\n&#10095;&#160;an earlier message\n\n" + rule + "\n&#10095;&#160;" + input + "\n" + rule + "\n  [max] ctx:89%\n</pre>\n"
}

func TestRexSend(t *testing.T) {
	placeholder := `<div style="display: inline;opacity: 0.5;">Try &quot;edit &lt;filepath&gt; to&#8230;&quot;</div>`
	for _, c := range []struct {
		name   string
		blocks [][3]string
		fg     map[string]string
		status string
		screen string
		psCmd  string
		want   string // empty: typed into block:A
	}{
		{"claude beside a shell", [][3]string{{"block:A", "window:W1", term}, {"block:B", "window:W1", term}},
			map[string]string{"block:A": rexClaudeFg, "block:B": rexShellFg}, rexIdle, rexScreen(placeholder), "", ""},
		{"empty input box", [][3]string{{"block:A", "window:W1", term}},
			map[string]string{"block:A": rexClaudeFg}, rexIdle, rexScreen(""), "", ""},
		{"claude working", [][3]string{{"block:A", "window:W1", term}},
			map[string]string{"block:A": rexClaudeFg}, `{"records":[{"state":"working"}]}`, rexScreen(""), "", ""},
		{"claude from npm", [][3]string{{"block:A", "window:W1", term}},
			map[string]string{"block:A": `{"foreground":{"pid":9,"name":"node","argv0":"node"}}`}, rexIdle, rexScreen(""), "node /usr/lib/node_modules/.bin/claude\n", ""},
		{"codex, no draft check", [][3]string{{"block:A", "window:W1", term}},
			map[string]string{"block:A": `{"foreground":{"pid":9,"name":"codex","argv0":"codex"}}`}, `{"records":[]}`, "", "", ""},
		{"other windows and blocks are not looked at", [][3]string{{"block:A", "window:W1", term}, {"block:X", "window:W2", term}, {"block:O", "window:W1", "com.superlogical.onboarding.onboarding"}},
			map[string]string{"block:A": rexClaudeFg}, rexIdle, rexScreen(""), "", ""},
		{"no other block", nil, nil, rexIdle, "", "", "同じ Rex の窓にほかの端末がありません"},
		{"only a shell", [][3]string{{"block:B", "window:W1", term}},
			map[string]string{"block:B": rexShellFg}, rexIdle, "", "", "AI がいません (動いているのは zsh)"},
		{"two agents", [][3]string{{"block:A", "window:W1", term}, {"block:B", "window:W1", term}},
			map[string]string{"block:A": rexClaudeFg, "block:B": rexClaudeFg}, rexIdle, "", "", "AI が 2 個あり"},
		{"dialog open", [][3]string{{"block:A", "window:W1", term}},
			map[string]string{"block:A": rexClaudeFg}, `{"records":[{"state":"blocked"}]}`, rexScreen(""), "", "ダイアログ"},
		{"draft left", [][3]string{{"block:A", "window:W1", term}},
			map[string]string{"block:A": rexClaudeFg}, rexIdle, rexScreen("half &amp; more"), "", "書きかけ (「half & more」)"},
		{"multi-line draft", [][3]string{{"block:A", "window:W1", term}},
			map[string]string{"block:A": rexClaudeFg}, rexIdle, rexScreen("\n  second line"), "", "書きかけ (「second line」)"},
		{"vim normal mode", nil, nil, "", "", "", "vim の NORMAL"},
		{"bash mode", [][3]string{{"block:A", "window:W1", term}},
			map[string]string{"block:A": rexClaudeFg}, rexIdle, "<pre>\n&#10095;&#160;earlier\n&#9472;&#9472;&#9472;&#9472;\n! ls\n</pre>", "", "入力欄が見当たりません"},
		{"an old blocked record", [][3]string{{"block:A", "window:W1", term}},
			map[string]string{"block:A": rexClaudeFg}, `{"records":[{"state":"blocked","updated_at":"2026-12-12T10:00:00+09:00"},{"state":"idle","updated_at":"2026-12-12T11:00:00+09:00"}]}`, rexScreen(""), "", ""},
		{"the latest record blocked", [][3]string{{"block:A", "window:W1", term}},
			map[string]string{"block:A": rexClaudeFg}, `{"records":[{"state":"idle","updated_at":"2026-12-12T10:00:00+09:00"},{"state":"blocked","updated_at":"2026-12-12T11:00:00+09:00"}]}`, rexScreen(""), "", "ダイアログ"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := &fakeRex{blocks: c.blocks, fg: c.fg, status: c.status, screen: c.screen, psCmd: c.psCmd}
			r := f.target().Rex
			if c.name == "vim normal mode" {
				f.blocks, f.fg, f.status, f.screen = [][3]string{{"block:A", "window:W1", term}}, map[string]string{"block:A": rexClaudeFg}, rexIdle, rexScreen("")
				r.ClaudeVim = func() bool { return true }
			}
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

func TestRexSendSetup(t *testing.T) {
	for _, c := range []struct {
		name string
		rex  Rex
		want string
	}{
		{"no rex", Rex{Run: (&fakeRex{}).run, Block: "block:V"}, "PATH にありません"},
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

func TestClaudeDraft(t *testing.T) {
	for _, c := range []struct {
		name, screen, want string
		ok                 bool
	}{
		{"placeholder", rexScreen(`<div style="display: inline;opacity: 0.5;">Try it</div>`), "", true},
		{"empty", rexScreen(""), "", true},
		{"typed", rexScreen("hi&#160;there"), "hi there", true},
		{"no input box", "<pre>\n&#10095;&#160;an earlier message\n</pre>\n", "", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got, ok := claudeDraft(c.screen); got != c.want || ok != c.ok {
				t.Fatalf("got %q %v, want %q %v", got, ok, c.want, c.ok)
			}
		})
	}
}

func TestAdapterNameRex(t *testing.T) {
	if AdapterName(" Rex ") != "rex" {
		t.Fatal(AdapterName(" Rex "))
	}
}

// A draft or a dialog leaves the send unsent: the person clears it and
// presses s again, which then types it.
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

// In vim's INSERT mode it types.
func TestRexSendVimInsert(t *testing.T) {
	f := &fakeRex{blocks: [][3]string{{"block:A", "window:W1", term}}, fg: map[string]string{"block:A": rexClaudeFg}, status: rexIdle, screen: rexScreen("") + "  -- INSERT -- ⏵⏵ auto mode on\n"}
	r := f.target().Rex
	r.ClaudeVim = func() bool { return true }
	if err := r.send(context.Background(), "hello"); err != nil || len(f.typed) != 1 {
		t.Fatalf("err %v, typed %v", err, f.typed)
	}
}
