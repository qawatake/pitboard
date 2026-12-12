package page

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

// Ghostty is how the ghostty adapter reaches Ghostty and the system: Run
// runs a program (osascript, ps) and gives its output, and PID is the
// viewer's own process. Tests give a stand-in Run: no test runs osascript.
//
// The adapter types into the other terminal of the Ghostty tab the viewer
// runs in (the AI on one side, the viewer on the other), found again on
// every send (Ghostty's ids change when it restarts). It types only when
// that terminal's foreground process is an AI agent (claude or codex). It
// pastes the text with 'input text' and presses Enter with 'send key', both
// aimed at the terminal by id: nothing is activated or focused, so the
// person's frontmost app, window, tab and pane stay as they are.
type Ghostty struct {
	Run func(ctx context.Context, name string, args ...string) (string, error)
	PID int
}

// ghosttyAgents are the foreground programs the adapter types into.
var ghosttyAgents = map[string]bool{"claude": true, "codex": true}

// ghosttyRuntimes run an agent installed as a script (npm and the like).
var ghosttyRuntimes = map[string]bool{"node": true, "bun": true, "deno": true}

// ghosttyFind lists the other terminals in the tab holding the terminal
// whose tty is the first argument: "found", then one "ID<TAB>TTY" line each;
// or "not running", or "not found". Text comes in through argv, so nothing
// needs quoting. ("tab" names a class inside the tell block, hence the
// character ids.)
var ghosttyFind = []string{
	`on run argv`,
	`set own to item 1 of argv`,
	`set sep to character id 9`,
	`set nl to character id 10`,
	`if application "Ghostty" is not running then return "not running"`,
	`tell application "Ghostty"`,
	`repeat with w in windows`,
	`repeat with t in tabs of w`,
	`set ts to terminals of t`,
	`set found to false`,
	`repeat with x in ts`,
	`if (tty of x as text) is own then set found to true`,
	`end repeat`,
	`if found then`,
	`set out to "found" & nl`,
	`repeat with x in ts`,
	`if (tty of x as text) is not own then set out to out & (id of x as text) & sep & (tty of x as text) & nl`,
	`end repeat`,
	`return out`,
	`end if`,
	`end repeat`,
	`end repeat`,
	`end tell`,
	`return "not found"`,
	`end run`,
}

// ghosttyType pastes the second argument into the terminal whose id is the
// first, then presses Enter there (a paste alone does not submit). Ghostty
// may have quit since the lookup: it says "not running" then, before any
// tell, which would launch Ghostty (and bring it to the front).
var ghosttyType = []string{
	`on run argv`,
	`set target to item 1 of argv`,
	`if application "Ghostty" is not running then return "not running"`,
	`tell application "Ghostty"`,
	`input text (item 2 of argv) to terminal id target`,
	`send key "enter" to terminal id target`,
	`end tell`,
	`end run`,
}

// osascriptArgs is the osascript command line running script with args.
func osascriptArgs(script []string, args ...string) []string {
	var out []string
	for _, l := range script {
		out = append(out, "-e", l)
	}
	return append(out, args...)
}

// send types msg into the AI's terminal.
func (g Ghostty) send(ctx context.Context, msg string) error {
	if g.Run == nil {
		return errors.New("ghostty: 使えません")
	}
	own, err := g.ownTTY(ctx)
	if err != nil {
		return err
	}
	id, tty, err := g.target(ctx, own)
	if err != nil {
		return err
	}
	if err := g.checkAgent(ctx, tty); err != nil {
		return err
	}
	out, err := g.Run(ctx, "osascript", osascriptArgs(ghosttyType, id, msg)...)
	if err != nil {
		return osascriptError(err)
	}
	if strings.TrimSpace(out) == "not running" {
		return errGhosttyNotRunning
	}
	return nil
}

// errGhosttyNotRunning: Ghostty is not running (it is never launched).
var errGhosttyNotRunning = errors.New("ghostty: Ghostty が動いていません。viewer と AI を Ghostty の同じタブで動かしてください")

// osascriptError is err from osascript, with what the person can do: most
// often macOS has not let the terminal the viewer runs in control Ghostty
// (Automation, error -1743), or Ghostty is too old for its AppleScript.
func osascriptError(err error) error {
	s := err.Error()
	switch {
	case strings.Contains(s, "-1743") || strings.Contains(s, "Not authorized") || strings.Contains(s, "not allowed"):
		return fmt.Errorf("ghostty: Ghostty を操作する許可がありません。システム設定 > プライバシーとセキュリティ > オートメーション で、viewer を動かしている端末 (Ghostty) に Ghostty の操作を許可してください (%v)", err)
	case strings.Contains(s, "打ち切りました"):
		return fmt.Errorf("ghostty: %v。許可を求めるダイアログが出ていれば許可してください", err)
	}
	return fmt.Errorf("ghostty: Ghostty を操作できませんでした (%v)。AppleScript を持つ Ghostty (1.4 以降) が動いているか、システム設定 > プライバシーとセキュリティ > オートメーション で viewer の端末に Ghostty の操作が許可されているかを確かめてください", err)
}

// ownTTY is the viewer's controlling terminal, as a path (/dev/ttys003).
func (g Ghostty) ownTTY(ctx context.Context) (string, error) {
	out, err := g.Run(ctx, "ps", "-o", "tty=", "-p", fmt.Sprint(g.PID))
	if err != nil {
		return "", fmt.Errorf("送れませんでした: %w", err)
	}
	tty := strings.TrimSpace(out)
	if tty == "" || strings.HasPrefix(tty, "?") {
		return "", errors.New("ghostty: この viewer は端末の中で動いていません。Ghostty の中で pitboard view を動かしてください")
	}
	if !strings.HasPrefix(tty, "/dev/") {
		tty = "/dev/" + tty
	}
	return tty, nil
}

// target finds the one other terminal in the Ghostty tab of the terminal
// whose tty is own: its id and tty.
func (g Ghostty) target(ctx context.Context, own string) (id, tty string, err error) {
	out, err := g.Run(ctx, "osascript", osascriptArgs(ghosttyFind, own)...)
	if err != nil {
		return "", "", osascriptError(err)
	}
	lines := strings.Split(strings.TrimSpace(strings.ReplaceAll(out, "\r", "\n")), "\n")
	switch strings.TrimSpace(lines[0]) {
	case "found":
	case "not running":
		return "", "", errGhosttyNotRunning
	default:
		return "", "", fmt.Errorf("ghostty: この viewer の端末 (%s) が Ghostty に見つかりません。viewer を Ghostty の中で動かしてください", own)
	}
	type term struct{ id, tty string }
	var others []term
	for _, l := range lines[1:] {
		if i, t, ok := strings.Cut(strings.TrimSpace(l), "\t"); ok && i != "" {
			others = append(others, term{i, t})
		}
	}
	switch len(others) {
	case 1:
		return others[0].id, others[0].tty, nil
	case 0:
		return "", "", errors.New("ghostty: viewer と同じタブにほかのペインがなく、どのペインが AI か分かりません。AI と viewer を同じタブの 2 つのペインに並べてください")
	}
	return "", "", fmt.Errorf("ghostty: viewer と同じタブにほかのペインが %d 個あり、どれが AI か分かりません。AI と viewer だけのタブ (ペイン 2 つ) にしてください", len(others))
}

// checkAgent says whether the foreground process of tty is an AI agent; if
// not, the error names what is there. A process is an agent when its
// command line starts with claude or codex, or with a script runtime
// (ghosttyRuntimes) running one: Claude Code installed with npm runs as
// "node .../claude", whose comm is node. ("vim claude" is not an agent.)
func (g Ghostty) checkAgent(ctx context.Context, tty string) error {
	out, err := g.Run(ctx, "ps", "-t", strings.TrimPrefix(tty, "/dev/"), "-o", "stat=,command=")
	if err != nil {
		return fmt.Errorf("送れませんでした: %w", err)
	}
	var fg []string
	for _, l := range strings.Split(out, "\n") {
		f := strings.Fields(l)
		if len(f) < 2 || !strings.Contains(f[0], "+") {
			continue
		}
		prog := programName(f[1])
		if ghosttyAgents[prog] || (ghosttyRuntimes[prog] && len(f) > 2 && ghosttyAgents[programName(f[2])]) {
			return nil
		}
		fg = append(fg, prog)
	}
	if len(fg) == 0 {
		return fmt.Errorf("ghostty: 隣のペイン (%s) で AI が動いていません。打ち込みませんでした。AI (claude / codex) を動かしているペインの隣で viewer を開いてください", tty)
	}
	return fmt.Errorf("ghostty: 隣のペイン (%s) で動いているのは AI ではなく %s です。打ち込みませんでした。AI (claude / codex) を動かしているペインの隣で viewer を開いてください", tty, strings.Join(fg, ", "))
}

// programName is the name of the program a command-line word names: a
// login shell's leading "-", the directories and a script's extension
// (codex.js) dropped.
func programName(w string) string {
	n := filepath.Base(strings.TrimPrefix(w, "-"))
	for _, ext := range []string{".js", ".mjs", ".cjs"} {
		n = strings.TrimSuffix(n, ext)
	}
	return n
}
