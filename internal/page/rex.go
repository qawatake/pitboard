package page

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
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
// reports "blocked" to Rex then) and, for Claude Code, that its input box
// is on the screen, ready for text (not vim's NORMAL mode) and holds
// nothing half-typed. It never starts Rex (--autostart=false) and never
// changes what is focused.
type Rex struct {
	Run     func(ctx context.Context, name string, args ...string) (string, error)
	Program string
	Block   string
	// ClaudeVim says whether Claude Code edits its input box in vim mode
	// (its editorMode setting). Nil: not.
	ClaudeVim func() bool
}

// rex runs the rex CLI with args, never starting a Rex server.
func (r Rex) rex(ctx context.Context, args ...string) (string, error) {
	out, err := r.Run(ctx, r.Program, append([]string{"--autostart=false"}, args...)...)
	if ctx.Err() != nil {
		return "", fmt.Errorf("rex: Rex が %v のうちに答えませんでした", SendTimeout)
	}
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

// rexTypeTime is the least time left that typing needs: the text and
// Enter go in two calls, and the text must not be left without its Enter.
var rexTypeTime = time.Second

// rexEnterTimeout is how long pressing Enter after the text may take, on
// a deadline of its own.
var rexEnterTimeout = 2 * time.Second

// send types msg into the AI's block.
func (r Rex) send(ctx context.Context, msg string) error {
	if r.Run == nil {
		return errors.New("rex: 使えません")
	}
	if r.Program == "" {
		return errors.New("rex: rex (Rex の CLI) が見つかりません。Rex の中のシェルで viewer を開くか、rex を PATH に入れてください")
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
	if d, ok := ctx.Deadline(); ok && time.Until(d) < rexTypeTime {
		return fmt.Errorf("rex: 確かめるのに時間がかかり、打ち込む時間が残りませんでした (%v で打ち切り)", SendTimeout)
	}
	if _, err := r.rex(ctx, "send", "-b", block.id, "--", msg); err != nil {
		return err
	}
	// The text is in: Enter gets a deadline of its own, so that a slow
	// check above cannot leave the text without it.
	enter, cancel := context.WithTimeout(context.Background(), rexEnterTimeout)
	defer cancel()
	if _, err := r.rex(enter, "send-key", "-b", block.id, "enter"); err != nil {
		return err
	}
	return nil
}

// rexBlock is a terminal block holding an AI agent.
type rexBlock struct {
	id    string // the block's full id
	agent string // claude or codex
	pid   int    // the agent's process
}

// rexFlavorTerminal is the flavor prefix of Rex's terminal blocks (a
// shell, or a command run with rex run).
const rexFlavorTerminal = "com.superlogical.terminal."

// target finds the one block in the viewer's Rex window whose foreground
// program is an AI agent. A block that cannot be read stops it: it may be
// a second agent, and typing into the one found could reach the wrong AI.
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
		} `json:"blocks"`
	}
	if err := json.Unmarshal([]byte(out), &list); err != nil {
		return rexBlock{}, fmt.Errorf("rex: rex block ls: 読めませんでした: %v", err)
	}
	var agents []rexBlock
	var others []string
	var firstErr error
	for _, b := range list.Blocks {
		if b.WindowID != own.Block.WindowID || b.BlockID == own.Block.BlockID || !strings.HasPrefix(b.Flavor, rexFlavorTerminal) {
			continue
		}
		fg, err := r.foreground(ctx, b.BlockID)
		switch {
		case err != nil:
			if firstErr == nil {
				firstErr = err
			}
		case fg.agent != "":
			fg.id = b.BlockID
			agents = append(agents, fg.rexBlock)
		case fg.name != "":
			others = append(others, fg.name)
		}
	}
	if firstErr != nil {
		return rexBlock{}, firstErr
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
	return rexBlock{}, fmt.Errorf("rex: viewer と同じ Rex の窓に AI が %d 個あり、どれに送るか決められません。打ち込みませんでした。AI を 1 つだけ置いた窓で viewer を開いてください", len(agents))
}

// rexForeground is a block's foreground program: the AI agent it is
// (empty if none), its process, and otherwise its name.
type rexForeground struct {
	rexBlock
	name string
}

// foreground reads the foreground program of block. A runtime (node) is an
// agent when the script it runs is one, as Claude Code installed with npm
// is: then its command line is read with ps.
func (r Rex) foreground(ctx context.Context, block string) (rexForeground, error) {
	out, err := r.rex(ctx, "block", "call", "-b", block, "process")
	if err != nil {
		return rexForeground{}, err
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
		return rexForeground{}, fmt.Errorf("rex: rex block call process: 読めませんでした: %v", err)
	}
	fg := p.Foreground
	agent := func(n string) rexForeground { return rexForeground{rexBlock: rexBlock{agent: n, pid: fg.PID}} }
	// Claude Code's native build runs as a binary named by its version
	// (2.1.346), started as claude: argv0 and the invoked path say so.
	var name string
	for _, w := range []string{fg.Argv0, fg.InvokedPath, fg.Name} {
		if w == "" {
			continue
		}
		n := programName(w)
		if ghosttyAgents[n] {
			return agent(n), nil
		}
		if name == "" {
			name = n
		}
	}
	if ghosttyRuntimes[name] && fg.PID > 0 {
		cmd, err := r.Run(ctx, "ps", "-o", "command=", "-p", fmt.Sprint(fg.PID))
		if err == nil {
			if f := strings.Fields(cmd); len(f) > 1 && ghosttyAgents[programName(f[1])] {
				return agent(programName(f[1])), nil
			}
		}
	}
	return rexForeground{name: name}, nil
}

// checkReady says whether block's agent can take a typed message now: not
// waiting in a dialog (its typed text would become the dialog's answer),
// and, for Claude Code, with its input box on the screen, ready for text
// and holding nothing half-typed (it would be sent with it).
func (r Rex) checkReady(ctx context.Context, b rexBlock) error {
	out, err := r.rex(ctx, "block", "call", "-b", b.id, "program_status")
	if err != nil {
		return err
	}
	var st struct {
		Records []struct {
			State string `json:"state"`
			Owner struct {
				PID int `json:"pid"`
			} `json:"owner"`
		} `json:"records"`
	}
	if err := json.Unmarshal([]byte(out), &st); err != nil {
		return fmt.Errorf("rex: rex block call program_status: 読めませんでした: %v", err)
	}
	// The agent's own records (a program that ran before may have left
	// some): blocked if any is, working if any is. With none, whether it
	// is in a turn is not known.
	var blocked, working, known bool
	for _, rec := range st.Records {
		if b.pid != 0 && rec.Owner.PID != b.pid {
			continue
		}
		known = true
		blocked = blocked || rec.State == "blocked"
		working = working || rec.State == "working"
	}
	if blocked {
		return errNotNow{what: "AI がダイアログで答えを待っています", fix: "答えてから"}
	}
	if b.agent != "claude" {
		return nil
	}
	// stopped: the agent is known to be out of a turn, so no hook of its
	// will deliver the send; it is held back for the person to send again.
	// Not known (no record): it is recorded, for a hook to deliver.
	stopped := known && !working
	out, err = r.rex(ctx, "block", "call", "-b", b.id, "size")
	if err != nil {
		return err
	}
	var size struct {
		Rows int `json:"rows"`
	}
	if err := json.Unmarshal([]byte(out), &size); err != nil || size.Rows <= 0 {
		return fmt.Errorf("rex: rex block call size: 読めませんでした")
	}
	out, err = r.rex(ctx, "capture", "-b", b.id, "--format=html")
	if err != nil {
		return err
	}
	box, ok := claudeBox(screenOf(out, size.Rows))
	switch {
	case !ok:
		// Another mark than "❯" (bash mode, !, would run the typed line as
		// a command), or a menu over the box.
		return errNotNow{what: "AI の入力欄が見当たりません (! のモードやメニューなど)", fix: "ふつうの入力欄に戻してから", stopped: stopped}
	case r.ClaudeVim != nil && r.ClaudeVim() && !strings.Contains(box.footer, claudeInsert):
		// In vim's NORMAL mode the typed text would be taken as commands
		// ("[board]": its "a" starts inserting, and what comes before is
		// lost).
		return errNotNow{what: "AI の入力欄が vim の NORMAL モードです", fix: "i で INSERT にしてから", stopped: stopped}
	case box.draft != "":
		return errNotNow{what: fmt.Sprintf("AI の入力欄に書きかけ (「%s」) があります", shorten(box.draft, 16)), fix: "送るか消してから", stopped: stopped}
	}
	return nil
}

// screenOf is the last rows lines of capture (Rex's capture is the
// scrollback, then the screen, ending with a newline): what is on the
// screen now.
func screenOf(capture string, rows int) []string {
	lines := strings.Split(strings.TrimSuffix(capture, "\n"), "\n")
	return lines[max(len(lines)-rows, 0):]
}

// claudePrompt is the head of Claude Code's input box line in Rex's HTML
// capture: "❯" and a no-break space.
const claudePrompt = "&#10095;&#160;"

// dimRun is a run of text Rex renders dim (Claude Code's placeholder,
// "Try ..."), with what it holds.
var dimRun = regexp.MustCompile(`<div style="[^"]*opacity: [0-9.]+;[^"]*">.*?</div>`)

// tagRe is any HTML tag.
var tagRe = regexp.MustCompile(`<[^>]*>`)

// claudeRule is the horizontal rule above and below Claude Code's input box.
const claudeRule = "&#9472;&#9472;&#9472;&#9472;"

// claudeInsert is what Claude Code shows under its input box in vim's
// INSERT mode (nothing in NORMAL mode, as without vim).
const claudeInsert = "-- INSERT --"

// claudeVim says whether Claude Code's settings put its input box in vim
// mode: the editorMode of the first that sets it of settings.json and
// .claude.json in $CLAUDE_CONFIG_DIR, or without it, of
// ~/.claude/settings.json and ~/.claude.json.
func claudeVim() bool {
	home, _ := os.UserHomeDir()
	files := []string{filepath.Join(home, ".claude", "settings.json"), filepath.Join(home, ".claude.json")}
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		files = []string{filepath.Join(dir, "settings.json"), filepath.Join(dir, ".claude.json")}
	}
	for _, p := range files {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var s struct {
			EditorMode string `json:"editorMode"`
		}
		if json.Unmarshal(b, &s) == nil && s.EditorMode != "" {
			return s.EditorMode == "vim"
		}
	}
	return false
}

// claudeInput is Claude Code's input box as read from the screen: what is
// typed in it, and the text of the lines under it (its footer).
type claudeInput struct {
	draft, footer string
}

// claudeBox reads Claude Code's input box from the screen's lines of
// Rex's HTML capture. The box starts at the last line that starts with
// "❯ " right under a rule (earlier messages in the transcript start with
// "❯" too, but not under a rule) and runs to the next rule; only the
// footer may follow that rule (no rule after it). The dim placeholder is
// left out of the draft. ok is false when there is no such box (Claude
// Code shows another mark in its other modes, such as ! for bash, and a
// menu replaces the box).
func claudeBox(screen []string) (in claudeInput, ok bool) {
	for i := len(screen) - 1; i > 0; i-- {
		first, found := strings.CutPrefix(screen[i], claudePrompt)
		if !found || !strings.Contains(screen[i-1], claudeRule) {
			continue
		}
		end := -1
		for j := i + 1; j < len(screen); j++ {
			if strings.Contains(screen[j], claudeRule) {
				end = j
				break
			}
		}
		if end < 0 {
			return claudeInput{}, false
		}
		var parts []string
		for _, l := range append([]string{first}, screen[i+1:end]...) {
			if l = plainHTML(dimRun.ReplaceAllString(l, "")); l != "" {
				parts = append(parts, l)
			}
		}
		var footer []string
		for _, l := range screen[end+1:] {
			if strings.Contains(l, claudeRule) {
				return claudeInput{}, false
			}
			footer = append(footer, plainHTML(l))
		}
		return claudeInput{draft: strings.Join(parts, " "), footer: strings.Join(footer, "\n")}, true
	}
	return claudeInput{}, false
}

// plainHTML is the text of a line of Rex's HTML capture: tags dropped,
// entities read, no-break spaces as spaces, trimmed.
func plainHTML(l string) string {
	l = html.UnescapeString(tagRe.ReplaceAllString(l, ""))
	return strings.TrimSpace(strings.ReplaceAll(l, " ", " "))
}

// shorten cuts s to n characters, marking a cut with "…".
func shorten(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
