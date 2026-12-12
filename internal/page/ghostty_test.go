package page

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/qawatake/pitboard/internal/board"
)

// fakeGhostty stands in for osascript and ps: no test runs either. The
// viewer runs on ttys001; tab holds the other terminals of its tab (ID<TAB>TTY
// lines), or "not found" / "not running"; fg is what ps says for the
// target's tty. typed collects what was typed (terminal id, text).
type fakeGhostty struct {
	mu      sync.Mutex
	tab     string
	fg      string
	typeErr error
	quit    bool // Ghostty quit between the lookup and the typing
	calls   [][]string
	typed   [][2]string
}

func (f *fakeGhostty) run(ctx context.Context, name string, args ...string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, append([]string{name}, args...))
	switch {
	case name == "ps" && slices.Contains(args, "-p"):
		if !slices.Contains(args, "42") { // the viewer's own pid
			return "", errors.New("ps for another process")
		}
		return "ttys001\n", nil
	case name == "ps" && slices.Contains(args, "-t"):
		return f.fg, nil
	case name == "osascript" && slices.Contains(args, "input text (item 2 of argv) to terminal id target"):
		if f.typeErr != nil {
			return "", f.typeErr
		}
		if f.quit {
			return "not running\n", nil
		}
		f.typed = append(f.typed, [2]string{args[len(args)-2], args[len(args)-1]})
		return "", nil
	case name == "osascript":
		if args[len(args)-1] != "/dev/ttys001" {
			return "", errors.New("lookup by the wrong tty: " + args[len(args)-1])
		}
		return f.tab, nil
	}
	return "", errors.New("unexpected: " + name)
}

func (f *fakeGhostty) target() SendTarget {
	return SendTarget{Command: "ghostty", Ghostty: Ghostty{Run: f.run, PID: 42}}
}

const claudeFg = "Ss   /usr/bin/login\nS    -/bin/zsh\nS+   claude\nS+   caffeinate\n"

func TestGhosttyTarget(t *testing.T) {
	for _, c := range []struct {
		name, tab, want string
	}{
		{"one other pane", "found\nT2\t/dev/ttys002\n", ""},
		{"no other pane", "found\n", "同じタブにほかのペインがなく"},
		{"two other panes", "found\nT2\t/dev/ttys002\nT3\t/dev/ttys003\n", "ほかのペインが 2 個あり"},
		{"viewer not in Ghostty", "not found", "この viewer の端末 (/dev/ttys001) が Ghostty に見つかりません"},
		{"Ghostty not running", "not running", "Ghostty が動いていません"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := &fakeGhostty{tab: c.tab, fg: claudeFg}
			err := f.target().Ghostty.send(context.Background(), "hello")
			if c.want == "" {
				if err != nil || len(f.typed) != 1 || f.typed[0] != [2]string{"T2", "hello"} {
					t.Errorf("err %v, typed %q", err, f.typed)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.want) || len(f.typed) != 0 {
				t.Errorf("err %v, typed %q", err, f.typed)
			}
		})
	}
}

func TestGhosttyTypesOnlyIntoAnAgent(t *testing.T) {
	for _, c := range []struct {
		fg, want string
	}{
		{claudeFg, ""},
		{"Ss   -zsh\nS+   /opt/homebrew/bin/codex\n", ""},
		{"Ss+  -zsh\n", "動いているのは AI ではなく zsh です"},
		{"Ss   -zsh\nS+   vim\n", "AI ではなく vim です"},
		{"Ss   -zsh\nS    claude\n", "AI が動いていません"}, // claude not in the foreground does not count
		// npm installs: a runtime running the agent's script.
		{"Ss   -zsh\nS+   node /opt/homebrew/bin/claude --resume\n", ""},
		{"Ss   -zsh\nS+   node /usr/local/lib/node_modules/@openai/codex/bin/codex.js\n", ""},
		{"Ss   -zsh\nS+   node server.js\n", "AI ではなく node です"},
		{"Ss   -zsh\nS+   vim claude\n", "AI ではなく vim です"}, // an editor on a file named claude
		{"", "AI が動いていません"},
	} {
		f := &fakeGhostty{tab: "found\nT2\t/dev/ttys002\n", fg: c.fg}
		err := f.target().Ghostty.send(context.Background(), "hello")
		if c.want == "" && (err != nil || len(f.typed) != 1) {
			t.Errorf("%q: err %v, typed %q", c.fg, err, f.typed)
		}
		if c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want) || len(f.typed) != 0) {
			t.Errorf("%q: err %v, typed %q", c.fg, err, f.typed)
		}
	}
	// The target's tty is asked about, without /dev/.
	f := &fakeGhostty{tab: "found\nT2\t/dev/ttys002\n", fg: claudeFg}
	f.target().Ghostty.send(context.Background(), "x")
	if !slices.ContainsFunc(f.calls, func(c []string) bool { return slices.Equal(c, []string{"ps", "-t", "ttys002", "-o", "stat=,command="}) }) {
		t.Errorf("calls %q", f.calls)
	}
}

// The text goes to osascript as an argument of its own, as it is: quotes,
// backslashes and newlines need no escaping. No script activates or
// focuses anything.
func TestGhosttyPassesTextAsArgument(t *testing.T) {
	f := &fakeGhostty{tab: "found\nT2\t/dev/ttys002\n", fg: claudeFg}
	msg := "say \"hi\" \\ and\nnext line; end tell"
	if err := f.target().Ghostty.send(context.Background(), msg); err != nil {
		t.Fatal(err)
	}
	if len(f.typed) != 1 || f.typed[0][1] != msg {
		t.Errorf("typed %q", f.typed)
	}
	for _, c := range f.calls {
		if c[0] != "osascript" {
			continue
		}
		script := strings.Join(c[1:], " ")
		for _, w := range []string{"activate", "focus", "select tab", "front"} {
			if strings.Contains(script, w) {
				t.Errorf("script uses %q: %q", w, script)
			}
		}
	}
	for _, l := range slices.Concat(ghosttyFind, ghosttyType) {
		if strings.Contains(l, "activate") || strings.Contains(l, "focus") || strings.Contains(l, "select") {
			t.Errorf("script line %q", l)
		}
	}
}

// sendWith opens a board with a thought not sent, and sends to target.
func sendWith(t *testing.T, target SendTarget) (*Board, string) {
	t.Helper()
	UseSendTarget(t, target)
	b := open(t, src)
	impl := find(b.Page(false).Things, "impl")
	if _, err := b.Comment(impl.Target, "実装する", "まだ？"); err != nil {
		t.Fatal(err)
	}
	msg, err := b.Send(nil)
	if err != nil {
		t.Fatal(err)
	}
	return b, msg
}

func TestSendTypesTheContent(t *testing.T) {
	f := &fakeGhostty{tab: "found\nT2\t/dev/ttys002\n", fg: claudeFg}
	b, msg := sendWith(t, f.target())
	if msg != "送りました" || len(f.typed) != 1 {
		t.Fatalf("msg %q, typed %q", msg, f.typed)
	}
	if typed := f.typed[0][1]; !strings.HasPrefix(typed, "pitboard (from the board):\nthought ") || !strings.Contains(typed, "まだ？") || !strings.Contains(typed, "settle N") {
		t.Errorf("typed %q", typed)
	}
	// Delivered: changes has nothing more.
	if lines, _ := b.Store.Changes(); len(lines) != 0 {
		t.Errorf("delivered twice: %q", lines)
	}
}

// Typing fails: the send is recorded as usual and not delivered (a
// waiter, or changes, delivers it), and the error is shown.
func TestSendFallsBackWhenTypingFails(t *testing.T) {
	f := &fakeGhostty{tab: "found\nT2\t/dev/ttys002\n", fg: "Ss+  -zsh\n"}
	b, msg := sendWith(t, f.target())
	if !strings.HasPrefix(msg, "送りました。ただ AI を起こせなかったので") || !strings.Contains(msg, "zsh") {
		t.Errorf("msg %q", msg)
	}
	if evs := b.Store.Events(); evs[len(evs)-1].Op != "send" {
		t.Errorf("not recorded: %+v", evs)
	}
	if lines, _ := b.Store.Changes(); len(lines) != 1 {
		t.Errorf("changes after a failed type: %q", lines)
	}
	f = &fakeGhostty{tab: "found\nT2\t/dev/ttys002\n", fg: claudeFg, typeErr: errors.New("osascript: boom")}
	_, msg = sendWith(t, f.target())
	if !strings.Contains(msg, "boom") {
		t.Errorf("msg %q", msg)
	}
}

// Nothing set: nothing is typed, the send is recorded, and the person is
// told how to set it up.
func TestSendUnsetTypesNothing(t *testing.T) {
	f := &fakeGhostty{tab: "found\nT2\t/dev/ttys002\n", fg: claudeFg}
	_, herdr := fakeHerdrFile(t)
	target := SendTarget{Herdr: herdr, Ghostty: Ghostty{Run: f.run}}
	b, msg := sendWith(t, target)
	if !strings.Contains(msg, "viewer を動かすシェルで PITBOARD_SEND を ghostty / herdr / コマンドのどれかに設定して") || len(f.calls) != 0 {
		t.Errorf("msg %q, calls %q", msg, f.calls)
	}
	if _, err := os.Stat(herdr + ".ran"); err == nil {
		t.Error("herdr ran without being named")
	}
	if lines, _ := b.Store.Changes(); len(lines) != 1 {
		t.Errorf("changes: %q", lines)
	}
}

// herdr runs only when named, even when it is given.
func TestSendHerdrOnlyWhenNamed(t *testing.T) {
	generousTimeout(t)
	_, herdr := fakeHerdrFile(t)
	sendWith(t, SendTarget{Command: "ghostty", Herdr: herdr, Ghostty: Ghostty{Run: (&fakeGhostty{tab: "not found"}).run}})
	if _, err := os.Stat(herdr + ".ran"); err == nil {
		t.Error("herdr ran for ghostty")
	}
	sendWith(t, SendTarget{Command: "herdr", Herdr: herdr})
	if _, err := os.Stat(herdr + ".ran"); err != nil {
		t.Error("herdr did not run when named")
	}
	_, msg := sendWith(t, SendTarget{Command: "herdr"})
	if !strings.Contains(msg, "herdr が PATH にありません。herdr を入れるか、herdr が PATH にあるシェルで viewer を開き直すか、PITBOARD_SEND を変えてください") {
		t.Errorf("msg %q", msg)
	}
}

// generousTimeout lets sending take long (until t ends): a test running a
// stand-in program must not fail because the machine is busy.
func generousTimeout(t *testing.T) {
	t.Helper()
	prev := SendTimeout
	SendTimeout = time.Minute
	t.Cleanup(func() { SendTimeout = prev })
}

// fakeHerdrFile writes a herdr that leaves HERDR.ran and lists no agent.
func fakeHerdrFile(t *testing.T) (dir, herdr string) {
	t.Helper()
	dir = t.TempDir()
	herdr = dir + "/herdr"
	if err := os.WriteFile(herdr, []byte("#!/bin/sh\ntouch "+herdr+".ran\necho '{}'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir, herdr
}

// Only hide: nothing to wake the AI for, nothing is typed.
func TestSendOnlyHideTypesNothing(t *testing.T) {
	f := &fakeGhostty{tab: "found\nT2\t/dev/ttys002\n", fg: claudeFg}
	UseSendTarget(t, f.target())
	b := open(t, src)
	b.Store.Append(board.Event{Op: "hide", Key: "-|x", Title: "x"})
	if msg, err := b.Send(nil); err != nil || msg != "送りました" || len(f.calls) != 0 {
		t.Errorf("msg %q %v, calls %q", msg, err, f.calls)
	}
}

// A 'wait' waiting when the send is typed ends without delivering it again.
func TestSendTypedEndsWait(t *testing.T) {
	f := &fakeGhostty{tab: "found\nT2\t/dev/ttys002\n", fg: claudeFg}
	UseSendTarget(t, f.target())
	b := open(t, src)
	var out strings.Builder
	var mu sync.Mutex
	done := make(chan error)
	go func() {
		var buf strings.Builder
		err := b.Store.Wait(context.Background(), 0, &buf)
		mu.Lock()
		out.WriteString(buf.String())
		mu.Unlock()
		done <- err
	}()
	deadline := time.Now().Add(2 * time.Second)
	for b.Store.Waiter() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	impl := find(b.Page(false).Things, "impl")
	if _, err := b.Comment(impl.Target, "実装する", "まだ？"); err != nil {
		t.Fatal(err)
	}
	if msg, err := b.Send(nil); err != nil || msg != "送りました" || len(f.typed) != 1 {
		t.Fatalf("msg %q %v, typed %q", msg, err, f.typed)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("wait did not end after the typed send")
	}
	mu.Lock()
	defer mu.Unlock()
	if got := out.String(); strings.Contains(got, "まだ？") || !strings.Contains(got, board.DeliveredNote) {
		t.Errorf("wait printed %q", got)
	}
}

// Typing fails while 'wait' waits: wait delivers it.
func TestSendTypingFailsWaitDelivers(t *testing.T) {
	f := &fakeGhostty{tab: "found\n", fg: claudeFg}
	UseSendTarget(t, f.target())
	b := open(t, src)
	var buf strings.Builder
	done := make(chan error)
	go func() { done <- b.Store.Wait(context.Background(), 0, &buf) }()
	deadline := time.Now().Add(2 * time.Second)
	for b.Store.Waiter() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	impl := find(b.Page(false).Things, "impl")
	b.Comment(impl.Target, "実装する", "まだ？")
	msg, err := b.Send(nil)
	if err != nil || !strings.HasPrefix(msg, "送りました。打ち込めなかったので、待っている AI に届けます。\n") {
		t.Errorf("msg %q %v", msg, err)
	}
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("wait did not end")
	}
	if !strings.Contains(buf.String(), "まだ？") {
		t.Errorf("wait printed %q", buf.String())
	}
}

// The built-in adapters are named in any case.
func TestAdapterNameAnyCase(t *testing.T) {
	for in, want := range map[string]string{"Ghostty": "ghostty", " GHOSTTY ": "ghostty", "HERDR": "herdr", "Herdr": "herdr", "tmux send-keys X": "tmux send-keys X", "": ""} {
		if got := AdapterName(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
	f := &fakeGhostty{tab: "found\nT2\t/dev/ttys002\n", fg: claudeFg}
	target := f.target()
	target.Command = "Ghostty"
	if _, msg := sendWith(t, target); msg != "送りました" || len(f.typed) != 1 {
		t.Errorf("Ghostty: %q, typed %q", msg, f.typed)
	}
	generousTimeout(t)
	_, herdr := fakeHerdrFile(t)
	sendWith(t, SendTarget{Command: "HERDR", Herdr: herdr})
	if _, err := os.Stat(herdr + ".ran"); err != nil {
		t.Error("HERDR did not run herdr")
	}
}

// osascript failing says what the person can do.
func TestGhosttyOsascriptErrors(t *testing.T) {
	for _, c := range []struct{ err, want string }{
		{"osascript: exit status 1: execution error: Not authorized to send Apple events to Ghostty. (-1743)", "オートメーション で、viewer を動かしている端末 (Ghostty) に Ghostty の操作を許可してください"},
		{"osascript: exit status 1: syntax error: Expected end of line (-2741)", "Ghostty (1.4 以降) が動いているか"},
		{"osascript: 5s で打ち切りました", "許可を求めるダイアログが出ていれば許可してください"},
	} {
		run := func(ctx context.Context, name string, args ...string) (string, error) {
			if name == "ps" {
				return "ttys001\n", nil
			}
			return "", errors.New(c.err)
		}
		_, msg := sendWith(t, SendTarget{Command: "ghostty", Ghostty: Ghostty{Run: run}})
		if !strings.Contains(msg, c.want) || !strings.Contains(msg, c.err) {
			t.Errorf("%q: %q", c.err, msg)
		}
	}
}

// A send of answers only is typed without the settle line (nothing to settle).
func TestTypedAnswerHasNoSettleLine(t *testing.T) {
	f := &fakeGhostty{tab: "found\nT2\t/dev/ttys002\n", fg: claudeFg}
	UseSendTarget(t, f.target())
	b := open(t, src)
	b.Store.Append(board.Event{Op: "react", ID: "q", Value: "a"})
	if msg, err := b.Send(nil); err != nil || msg != "送りました" || len(f.typed) != 1 {
		t.Fatalf("msg %q %v, typed %q", msg, err, f.typed)
	}
	if typed := f.typed[0][1]; strings.Contains(typed, "Settle") || !strings.HasPrefix(typed, "pitboard (from the board):\n") {
		t.Errorf("typed %q", typed)
	}
}

// Ghostty is never launched: both scripts ask whether it runs before any
// tell, and one that quit between the lookup and the typing types nothing.
func TestGhosttyNeverLaunched(t *testing.T) {
	for _, script := range [][]string{ghosttyFind, ghosttyType} {
		check := slices.Index(script, `if application "Ghostty" is not running then return "not running"`)
		tell := slices.Index(script, `tell application "Ghostty"`)
		if check < 0 || tell < 0 || check > tell {
			t.Errorf("no running check before tell: %q", script)
		}
	}
	f := &fakeGhostty{tab: "found\nT2\t/dev/ttys002\n", fg: claudeFg, quit: true}
	_, msg := sendWith(t, f.target())
	if !strings.Contains(msg, "Ghostty が動いていません") || len(f.typed) != 0 {
		t.Errorf("msg %q, typed %q", msg, f.typed)
	}
}

// An answer is typed by its question and the option's text, without the
// key: "push = a" collided with letters the AI used in its own question.
func TestTypedAnswerWithoutKey(t *testing.T) {
	f := &fakeGhostty{tab: "found\nT2\t/dev/ttys002\n", fg: claudeFg}
	UseSendTarget(t, f.target())
	b := open(t, src)
	b.Store.Append(board.Event{Op: "react", ID: "q", Value: "a", Option: "ok、force push して", Title: "force push してよい？"})
	if _, err := b.Send(nil); err != nil || len(f.typed) != 1 {
		t.Fatalf("%v, typed %q", err, f.typed)
	}
	if typed := f.typed[0][1]; typed != "pitboard (from the board):\nanswer to \"force push してよい？\": ok、force push して" {
		t.Errorf("typed %q", typed)
	}
}
