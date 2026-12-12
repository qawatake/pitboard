package page

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/qawatake/pitboard/internal/board"
	"github.com/qawatake/pitboard/internal/radio"
)

// Send sends what the person has not sent: marks it all as sent (the AI
// gets it from 'changes'), then wakes the AI. progress is told what to
// show while waking takes time (it may take seconds). The message says how
// it went; when it is in two parts (what happened, then why and how to fix
// it) they are split by "\n".
//
// With $PITBOARD_SEND set (an adapter), what was sent is typed into the
// AI's chat as the person's message, whether or not a Stop hook or 'wait'
// waits, and counts as delivered once typed: the waiter then ends without
// delivering it again. If typing fails, the send is recorded as usual and
// the waiter (if any) delivers it.
func (b *Board) Send(progress func(msg string)) (string, error) {
	if !b.CanWrite() {
		return "", errCannotWrite
	}
	b.Load()
	n := b.Unsent
	if n == 0 {
		return "未送信のものはありません", nil
	}
	if msg, ok := b.sendByRadio(progress); ok {
		return msg, nil
	}
	target := sendTarget()
	if target.Command == "" {
		if err := b.recordSend(); err != nil {
			return "", err
		}
		// A Stop hook or 'pitboard wait' waiting for this send wakes the AI
		// by ending.
		if b.Store.Waiter() != 0 {
			return "送りました", nil
		}
		return "送りました。ただ AI が待っていないので、チャットで一言伝えてください。\n" + errNoTarget.Error(), nil
	}
	typed := b.Store.Preview()
	if !typed.NeedsAI || len(typed.Lines) == 0 {
		// Only hide / unhide: nothing to wake the AI for. They go with the
		// next delivery, as the Stop hook leaves them.
		if err := b.recordSend(); err != nil {
			return "", err
		}
		return "送りました", nil
	}
	if progress != nil {
		progress("送っています…")
	}
	// Typed first, recorded after: until the send is recorded, no waiter
	// delivers it, so it reaches the AI once.
	var err error
	if a := AdapterName(target.Command); (a == "ghostty" || a == "rex") && b.Browser {
		err = fmt.Errorf("%s: %w", a, errBrowserAdapter)
	} else {
		err = deliver(target, b.Store.Session, TypedMessage(b.Store, typed))
	}
	var later errNotNow
	if errors.As(err, &later) && later.stopped && b.Store.Waiter() == 0 {
		// The person can lift it (a draft in the input box) and send
		// again, and nothing else would deliver it now (the AI is not in a
		// turn, so no hook fires, and no Stop hook or 'wait' waits):
		// nothing is recorded, so what was to be sent stays unsent and s
		// sends it once they have. Otherwise it is recorded below, and a
		// waiter or the AI's next hook delivers it.
		return MsgHeldBack + "\n" + later.what + "。" + later.fix + "、もう一度 s", nil
	}
	if err == nil {
		_, rerr := b.Store.SendTyped(board.SendTime(), typed)
		b.Load()
		if rerr != nil {
			return "", fmt.Errorf("打ち込みましたが、送ったことを記録できませんでした: %w", rerr)
		}
		return "送りました", nil
	}
	if rerr := b.recordSend(); rerr != nil {
		return "", rerr
	}
	if b.Store.Waiter() != 0 {
		return "送りました。打ち込めなかったので、待っている AI に届けます。\n" + err.Error(), nil
	}
	return "送りました。ただ AI を起こせなかったので、チャットで一言伝えてください。\n" + err.Error(), nil
}

// sendByRadio hands the send to the radio the board is linked to (see
// package radio), from the terminal viewer and the browser alike. ok:
// the radio took it; otherwise sending goes on as without a radio.
func (b *Board) sendByRadio(progress func(string)) (msg string, ok bool) {
	if radioOff() || radio.Socket(b.Store.Dir) == "" {
		return "", false
	}
	if progress != nil {
		progress("送っています…")
	}
	reply, err := radio.Deliver(b.Store.Dir)
	b.Load()
	if errors.Is(err, radio.ErrNoAnswer) {
		// It may have typed it: delivering it another way could give it twice.
		return "radio に渡しましたが、返事がありません。AI のチャットに届いたか確かめてください", true
	}
	if err != nil {
		return "", false
	}
	word, _, _ := strings.Cut(reply, " ")
	switch word {
	case radio.ReplyOK:
		return "AI の入力欄に打ち込みました (radio)", true
	case radio.ReplyNothing:
		return "未送信のものはありません", true
	case radio.ReplyRefused:
		// Nothing recorded: what was to be sent stays unsent for s.
		return MsgHeldBack + "\nAI が打ち込みを受け取りませんでした (ダイアログやメニューが開いているかもしれません)。Enter は押していません。閉じてから、もう一度 s", true
	case radio.ReplyHeld:
		return "AI の入力欄に打ちかけの文があります。空いたら radio が届けます", true
	}
	// An error (the AI has moved on to another board): as without one.
	return "", false
}

// radioOff: tests never reach a real radio (a board in a test is linked
// to none, but a leftover link file must not type into a real AI).
var radioOff = func() bool { return testing.Testing() }

// errNotNow is an adapter's refusal to type now that the person can lift
// (a draft left in the input box, a dialog open): what is the case, fix
// how to lift it ("…してから"), stopped whether the AI is out of a turn
// (no hook of its would deliver the send). Stopped and with no waiter,
// sending leaves what was to be sent unsent, so that they can send it
// again once they have.
type errNotNow struct {
	what, fix string
	stopped   bool
}

func (e errNotNow) Error() string { return e.what }

// MsgHeldBack heads the message of a send left unsent (errNotNow): the
// screens show it as needing the person.
const MsgHeldBack = "送っていません。"

// recordSend appends the send mark: what is above it is what the AI gets
// from 'changes', whether or not it can be woken now.
func (b *Board) recordSend() error {
	if _, err := b.Store.Append(board.Event{Op: "send", T: board.SendTime()}); err != nil {
		return fmt.Errorf("送れませんでした: %w", err)
	}
	b.Load()
	return nil
}

// Sending wakes the AI from the board. A Stop hook or 'pitboard wait'
// delivers what was sent as its output. With an adapter named in
// $PITBOARD_SEND, the viewer also types what was sent into the AI's
// terminal, so that it arrives as the person's own chat message (the AI's
// permission checks count only those as the person's approval).

// SendTimeout is how long sending may take before it is cut off (tests
// shorten it).
var SendTimeout = 5 * time.Second

// errNoTarget means there is no way to wake the AI: no $PITBOARD_SEND. Its
// text says how to fix it, to the person.
var errNoTarget = errors.New(`viewer を動かすシェルで PITBOARD_SEND を ghostty / rex / herdr / コマンドのどれかに設定して viewer を開き直すか、AI に pitboard wait を動かしてもらってください (pitboard help send の最初)`)

// TypedMessage is what is typed into the AI's chat: one line (see
// board.TypedLine).
func TypedMessage(st *board.Store, typed board.Typed) string { return board.TypedLine(st, typed) }

// errBrowserAdapter: the browser's board (pitboard serve) never types
// through ghostty or rex, which find the AI beside the viewer. The server
// is one for every session, so the pane next to it is no session's AI;
// what was sent goes by the hook or 'wait'.
var errBrowserAdapter = errors.New("ブラウザの board (pitboard serve) からは打ち込みません。端末の viewer (pitboard view) から送ってください")

// SendTarget is how sending types into the AI's terminal: Command is
// $PITBOARD_SEND. "ghostty", "rex" and "herdr" name the built-in adapters
// (Ghostty, Rex and Herdr say how they reach the program); anything else is run with sh
// -c, with $PITBOARD_SESSION and $PITBOARD_MESSAGE set. Empty: nothing is
// typed.
type SendTarget struct {
	Command string
	Herdr   string  // the herdr program ("herdr"); empty: not on PATH
	Ghostty Ghostty // how "ghostty" reaches Ghostty
	Rex     Rex     // how "rex" reaches Rex
}

// sendTarget gives where sending goes: $PITBOARD_SEND. Inside a test
// binary it gives nothing, whatever the environment says: the person
// running the tests may have exported a command or an adapter that types
// into a real AI's terminal. Tests that send give their own target (with
// stand-ins for the programs) with UseSendTarget.
var sendTarget = func() SendTarget {
	if testing.Testing() {
		return SendTarget{}
	}
	t := SendTarget{Command: AdapterName(os.Getenv("PITBOARD_SEND"))}
	switch t.Command {
	case "herdr":
		if p, err := exec.LookPath("herdr"); err == nil {
			t.Herdr = p
		}
	case "ghostty":
		t.Ghostty = Ghostty{Run: runOutput, PID: os.Getpid()}
	case "rex":
		t.Rex = Rex{Run: runOutput, Program: rexProgram(), Block: os.Getenv("REX_BLOCK"), ClaudeVim: claudeVim}
	}
	return t
}

// AdapterName is $PITBOARD_SEND as sending reads it: trimmed, and the
// built-in adapters' names in any case ("Ghostty" is "ghostty").
func AdapterName(v string) string {
	v = strings.TrimSpace(v)
	if l := strings.ToLower(v); l == "ghostty" || l == "rex" || l == "herdr" {
		return l
	}
	return v
}

// rexProgram is the rex CLI: in $REX_BIN_DIR (Rex sets it in its
// terminals), or on PATH. Empty: not found.
func rexProgram() string {
	// Rex's own first: another program named rex may come first on PATH.
	if d := os.Getenv("REX_BIN_DIR"); d != "" {
		p := filepath.Join(d, "rex")
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return p
		}
	}
	if p, err := exec.LookPath("rex"); err == nil {
		return p
	}
	return ""
}

// UseSendTarget makes sending go to target until t ends (for tests; not
// for parallel ones, as it changes what the whole package sends to).
func UseSendTarget(t testing.TB, target SendTarget) {
	t.Helper()
	prev := sendTarget
	sendTarget = func() SendTarget { return target }
	t.Cleanup(func() { sendTarget = prev })
}

// deliver types msg into the terminal of the AI of session through target.
// The error's text says why it failed and how to fix it.
func deliver(target SendTarget, session, msg string) error {
	ctx, cancel := context.WithTimeout(context.Background(), SendTimeout)
	defer cancel()
	switch AdapterName(target.Command) {
	case "":
		return errNoTarget
	case "ghostty":
		return target.Ghostty.send(ctx, msg)
	case "rex":
		return target.Rex.send(ctx, msg)
	case "herdr":
		herdr := target.Herdr
		if herdr == "" {
			return errors.New("PITBOARD_SEND は herdr ですが、herdr が PATH にありません。herdr を入れるか、herdr が PATH にあるシェルで viewer を開き直すか、PITBOARD_SEND を変えてください")
		}
		pane, err := herdrPane(ctx, herdr, session)
		if err != nil {
			return err
		}
		if err := runQuiet(ctx, exec.CommandContext(ctx, herdr, "agent", "prompt", pane, msg), "herdr agent prompt"); err != nil {
			return fmt.Errorf("送れませんでした: %w", err)
		}
		return nil
	}
	c := exec.CommandContext(ctx, "sh", "-c", target.Command)
	c.Env = append(os.Environ(), "PITBOARD_SESSION="+session, "PITBOARD_MESSAGE="+msg)
	if err := runQuiet(ctx, c, "PITBOARD_SEND"); err != nil {
		return fmt.Errorf("送れませんでした: %w", err)
	}
	return nil
}

// runOutput runs the program name and gives its output.
func runOutput(ctx context.Context, name string, args ...string) (string, error) {
	c := exec.CommandContext(ctx, name, args...)
	var out bytes.Buffer
	c.Stdout = &out
	if err := runQuiet(ctx, c, name); err != nil {
		return "", err
	}
	return out.String(), nil
}

// shortID is the head of a session id, as shown to the person.
func shortID(s string) string {
	if r := []rune(s); len(r) > 8 {
		return string(r[:8])
	}
	return s
}

// herdrPane finds the pane of the agent whose session is session, asking
// the herdr program herdr.
func herdrPane(ctx context.Context, herdr, session string) (string, error) {
	c := exec.CommandContext(ctx, herdr, "agent", "list")
	var out bytes.Buffer
	c.Stdout = &out
	if err := runQuiet(ctx, c, "herdr agent list"); err != nil {
		return "", fmt.Errorf("送れませんでした: %w", err)
	}
	var list struct {
		Result struct {
			Agents []struct {
				PaneID       string `json:"pane_id"`
				AgentSession struct {
					Value string `json:"value"`
				} `json:"agent_session"`
			} `json:"agents"`
		} `json:"result"`
	}
	if err := json.Unmarshal(out.Bytes(), &list); err != nil {
		return "", fmt.Errorf("送れませんでした: herdr agent list: 読めませんでした: %v", err)
	}
	for _, a := range list.Result.Agents {
		if a.AgentSession.Value == session && a.PaneID != "" {
			return a.PaneID, nil
		}
	}
	return "", fmt.Errorf("herdr にこのセッション (%s) の AI がいません。AI を herdr の中で動かしてください", shortID(session))
}

// runQuiet runs c without the terminal (no stdin; output is not shown) and
// turns a failure into an error carrying the first line of its stderr.
func runQuiet(ctx context.Context, c *exec.Cmd, name string) error {
	var stderr bytes.Buffer
	c.Stdin = nil
	if c.Stdout == nil {
		c.Stdout = &bytes.Buffer{}
	}
	c.Stderr = &stderr
	c.WaitDelay = 500 * time.Millisecond // a child left holding the pipes does not keep us waiting
	err := c.Run()
	if err == nil {
		return nil
	}
	if ctx.Err() == context.DeadlineExceeded {
		return fmt.Errorf("%s: %v で打ち切りました", name, SendTimeout)
	}
	first, _, _ := strings.Cut(strings.TrimSpace(stderr.String()), "\n")
	if first = clean(strings.TrimSpace(first)); first != "" {
		return fmt.Errorf("%s: %v: %s", name, err, first)
	}
	return fmt.Errorf("%s: %v", name, err)
}

// clean drops control characters but newlines (a command's output may
// hold escapes), and widens tabs.
func clean(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\t':
			b.WriteString("    ")
		case r == '\n' || (r >= 0x20 && r != 0x7f && !(r >= 0x80 && r < 0xa0)):
			b.WriteRune(r)
		}
	}
	return b.String()
}
