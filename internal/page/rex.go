package page

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"regexp"
	"strings"
)

// Rex is how the rex adapter reaches Rex (a terminal multiplexer built on
// Ghostty) through its CLI: Run runs a program (rex, ps) and gives its
// output, Program is the rex CLI (empty: not found), and Block is the
// viewer's own block ($REX_BLOCK, set in every Rex terminal). Tests give a
// stand-in Run: no test runs rex.
//
// The adapter types into the one terminal block, in the Rex window the
// viewer runs in, whose foreground program is an AI agent (claude or
// codex); other blocks (a shell, a log) may sit beside them. It is found
// again on every send. Rex tells more than Ghostty does, so before typing
// it also makes sure the agent is not waiting in a dialog (Claude Code
// reports "blocked" to Rex then) and, for Claude Code, that the person has
// left nothing half-typed in its input box. It never starts Rex
// (--autostart=false) and never changes what is focused.
type Rex struct {
	Run     func(ctx context.Context, name string, args ...string) (string, error)
	Program string
	Block   string
}

// rex runs the rex CLI with args, never starting a Rex server.
func (r Rex) rex(ctx context.Context, args ...string) (string, error) {
	out, err := r.Run(ctx, r.Program, append([]string{"--autostart=false"}, args...)...)
	if err != nil {
		return "", rexError(err)
	}
	return out, nil
}

// rexError is err from the rex CLI, with what the person can do: most
// often Rex is not running, or its Remote Control is off (the CLI then
// cannot reach it from outside the app).
func rexError(err error) error {
	return fmt.Errorf("rex: Rex を操作できませんでした (%v)。Rex が動いているか、Rex の Settings → General → Remote Control が on かを確かめてください", err)
}

// send types msg into the AI's block.
func (r Rex) send(ctx context.Context, msg string) error {
	if r.Run == nil {
		return errors.New("rex: 使えません")
	}
	if r.Program == "" {
		return errors.New("rex: rex (Rex の CLI) が PATH にありません。Rex の中のシェルで viewer を開くか、rex を PATH に入れてください")
	}
	if r.Block == "" {
		return errors.New("rex: この viewer は Rex の中で動いていません ($REX_BLOCK がありません)。AI と同じ Rex の窓で pitboard view を動かしてください")
	}
	block, err := r.target(ctx)
	if err != nil {
		return err
	}
	if err := r.checkReady(ctx, block); err != nil {
		return err
	}
	if _, err := r.rex(ctx, "send", "-b", block.id, "--", msg); err != nil {
		return err
	}
	if _, err := r.rex(ctx, "send-key", "-b", block.id, "enter"); err != nil {
		return err
	}
	return nil
}

// rexBlock is a terminal block holding an AI agent.
type rexBlock struct {
	id    string // the block's full id
	agent string // claude or codex
}

// rexFlavorTerminal is the flavor prefix of Rex's terminal blocks (a
// shell, or a command run with rex run).
const rexFlavorTerminal = "com.superlogical.terminal."

// target finds the one block in the viewer's Rex window whose foreground
// program is an AI agent.
func (r Rex) target(ctx context.Context) (rexBlock, error) {
	out, err := r.rex(ctx, "block", "inspect", r.Block, "--json")
	if err != nil {
		return rexBlock{}, err
	}
	var own struct {
		SessionID string `json:"session_id"`
		Block     struct {
			BlockID  string `json:"block_id"`
			WindowID string `json:"window_id"`
		} `json:"block"`
	}
	if err := json.Unmarshal([]byte(out), &own); err != nil || own.SessionID == "" || own.Block.WindowID == "" {
		return rexBlock{}, fmt.Errorf("rex: この viewer の block (%s) が Rex に見つかりません。viewer を Rex の中で開き直してください", r.Block)
	}
	out, err = r.rex(ctx, "block", "ls", "-s", own.SessionID, "--json")
	if err != nil {
		return rexBlock{}, err
	}
	var list struct {
		Blocks []struct {
			BlockID  string `json:"block_id"`
			Flavor   string `json:"flavor"`
			WindowID string `json:"window_id"`
			Label    string `json:"label"`
		} `json:"blocks"`
	}
	if err := json.Unmarshal([]byte(out), &list); err != nil {
		return rexBlock{}, fmt.Errorf("rex: rex block ls: 読めませんでした: %v", err)
	}
	var agents []rexBlock
	var others []string
	for _, b := range list.Blocks {
		if b.WindowID != own.Block.WindowID || b.BlockID == own.Block.BlockID || !strings.HasPrefix(b.Flavor, rexFlavorTerminal) {
			continue
		}
		agent, fg, err := r.foreground(ctx, b.BlockID)
		if err != nil {
			return rexBlock{}, err
		}
		if agent != "" {
			agents = append(agents, rexBlock{id: b.BlockID, agent: agent})
		} else if fg != "" {
			others = append(others, fg)
		}
	}
	switch len(agents) {
	case 1:
		return agents[0], nil
	case 0:
		if len(others) == 0 {
			return rexBlock{}, errors.New("rex: viewer と同じ Rex の窓にほかの端末がありません。打ち込みませんでした。AI (claude / codex) を動かしている block と同じ窓で viewer を開いてください")
		}
		return rexBlock{}, fmt.Errorf("rex: viewer と同じ Rex の窓に AI がいません (動いているのは %s)。打ち込みませんでした。AI (claude / codex) を動かしている block と同じ窓で viewer を開いてください", strings.Join(others, ", "))
	}
	return rexBlock{}, fmt.Errorf("rex: viewer と同じ Rex の窓に AI が %d ついて、どれに送るか分かりません。打ち込みませんでした。AI 1 つと viewer の窓にしてください", len(agents))
}

// foreground says which AI agent is the foreground program of block (empty
// if none), and the name of that program otherwise. A runtime (node) is an
// agent when the script it runs is one, as Claude Code installed with npm
// is: then its command line is read with ps.
func (r Rex) foreground(ctx context.Context, block string) (agent, name string, err error) {
	out, err := r.rex(ctx, "block", "call", "-b", block, "process")
	if err != nil {
		return "", "", err
	}
	var p struct {
		Foreground struct {
			PID         int    `json:"pid"`
			Name        string `json:"name"`
			Argv0       string `json:"argv0"`
			InvokedPath string `json:"invoked_path"`
		} `json:"foreground"`
	}
	if err := json.Unmarshal([]byte(out), &p); err != nil {
		return "", "", fmt.Errorf("rex: rex block call process: 読めませんでした: %v", err)
	}
	fg := p.Foreground
	// Claude Code's native build runs as a binary named by its version
	// (2.1.346), started as claude: argv0 and the invoked path say so.
	for _, w := range []string{fg.Argv0, fg.InvokedPath, fg.Name} {
		if n := programName(w); ghosttyAgents[n] {
			return n, "", nil
		}
	}
	name = programName(fg.Argv0)
	if name == "" {
		name = programName(fg.Name)
	}
	if ghosttyRuntimes[name] && fg.PID > 0 {
		cmd, err := r.Run(ctx, "ps", "-o", "command=", "-p", fmt.Sprint(fg.PID))
		if err == nil {
			if f := strings.Fields(cmd); len(f) > 1 && ghosttyAgents[programName(f[1])] {
				return programName(f[1]), "", nil
			}
		}
	}
	return "", name, nil
}

// checkReady says whether block's agent can take a typed message now: not
// waiting in a dialog (its typed text would become the dialog's answer),
// and, for Claude Code, with nothing half-typed in its input box (it would
// be sent with it).
func (r Rex) checkReady(ctx context.Context, b rexBlock) error {
	out, err := r.rex(ctx, "block", "call", "-b", b.id, "program_status")
	if err != nil {
		return err
	}
	var st struct {
		Records []struct {
			State string `json:"state"`
		} `json:"records"`
	}
	if err := json.Unmarshal([]byte(out), &st); err != nil {
		return fmt.Errorf("rex: rex block call program_status: 読めませんでした: %v", err)
	}
	for _, rec := range st.Records {
		if rec.State == "blocked" {
			return errNotNow{errors.New("rex: AI がダイアログ (選択や許可) で答えを待っています。打ち込むとその答えになるためです。ダイアログに答えてから s で送ってください")}
		}
	}
	if b.agent != "claude" {
		return nil
	}
	out, err = r.rex(ctx, "capture", "-b", b.id, "--format=html")
	if err != nil {
		return err
	}
	if draft := claudeDraft(out); draft != "" {
		return errNotNow{fmt.Errorf("rex: AI の入力欄に書きかけの文があります (%s)。一緒に送られてしまうためです。書きかけを送るか消してから s で送ってください", shorten(draft, 20))}
	}
	return nil
}

// claudePrompt is the head of Claude Code's input box line in Rex's HTML
// capture: "❯" and a no-break space.
const claudePrompt = "&#10095;&#160;"

// dimRun is a run of text Rex renders dim (Claude Code's placeholder,
// "Try ..."), with what it holds.
var dimRun = regexp.MustCompile(`<div style="display: inline;opacity: [0-9.]+;">.*?</div>`)

// tagRe is any HTML tag.
var tagRe = regexp.MustCompile(`<[^>]*>`)

// claudeRule is the horizontal rule above Claude Code's input box.
const claudeRule = "&#9472;&#9472;&#9472;&#9472;"

// claudeDraft is what the person has typed into Claude Code's input box,
// read from Rex's HTML capture of its screen: the text after the last "❯ "
// that starts a line right under a rule (earlier messages in the
// transcript start with "❯ " too, but not under a rule), leaving out the
// dim placeholder. Empty: nothing typed (or no input box found).
func claudeDraft(capture string) string {
	lines := strings.Split(capture, "\n")
	for i := len(lines) - 1; i > 0; i-- {
		rest, ok := strings.CutPrefix(lines[i], claudePrompt)
		if !ok || !strings.Contains(lines[i-1], claudeRule) {
			continue
		}
		rest = dimRun.ReplaceAllString(rest, "")
		rest = tagRe.ReplaceAllString(rest, "")
		return strings.TrimSpace(strings.ReplaceAll(html.UnescapeString(rest), " ", " "))
	}
	return ""
}

// shorten cuts s to n characters, marking a cut with "…".
func shorten(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
