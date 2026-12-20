package viewer

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/qawatake/pitboard/internal/page"
	"github.com/qawatake/pitboard/internal/report"
)

// y copies the code of the cursor's line (page.CodesOf): one piece at
// once; with more, each gets a letter where it is drawn (before an inline
// code span, in the mark's column of a Code block's first row) and in the
// list on the bottom lines, and the next key picks one (esc, or any key
// no piece has, leaves).

// clipboardWrite puts text on the system clipboard (tests replace it):
// pbcopy on macOS; elsewhere wl-copy under Wayland, xclip under X11, when
// there is one (none: nil, OSC 52 is all there is).
var clipboardWrite = func(ctx context.Context, text string) error {
	return runFirst(ctx, clipCommands(runtime.GOOS, os.Getenv), text)
}

// clipCommands are the commands that may set the clipboard on goos, in the
// order to try them: wl-copy needs a Wayland display, xclip an X one (an
// X11 desktop may have wl-copy installed, which then fails).
func clipCommands(goos string, getenv func(string) string) [][]string {
	if goos == "darwin" {
		return [][]string{{"pbcopy"}}
	}
	var cmds [][]string
	if getenv("WAYLAND_DISPLAY") != "" {
		cmds = append(cmds, []string{"wl-copy"})
	}
	if getenv("DISPLAY") != "" {
		cmds = append(cmds, []string{"xclip", "-selection", "clipboard", "-i"})
	}
	return cmds
}

func runFirst(ctx context.Context, cmds [][]string, text string) error {
	for _, c := range cmds {
		if _, err := exec.LookPath(c[0]); err != nil {
			continue
		}
		return runClip(ctx, c, text)
	}
	return nil
}

// runClip runs command c with text on its stdin. Its stdout and stderr go
// to the null device, not to a pipe: xclip and wl-copy fork a child that
// stays to serve the selection, and a pipe it held would keep Run from
// returning. WaitDelay bounds the wait for what is left once c exits or
// ctx is done.
func runClip(ctx context.Context, c []string, text string) error {
	cmd := exec.CommandContext(ctx, c[0], c[1:]...)
	cmd.Stdin = strings.NewReader(text)
	cmd.WaitDelay = 500 * time.Millisecond
	// pbcopy reads its stdin in the locale's encoding: without a UTF-8
	// one (tmux from launchd, ssh with no LANG) Japanese would be garbled.
	// LC_ALL would win over LC_CTYPE, so it goes. (Only pbcopy: on
	// Linux, "UTF-8" is no locale name.)
	if c[0] == "pbcopy" {
		env := []string{"LC_CTYPE=UTF-8"}
		for _, e := range os.Environ() {
			if !strings.HasPrefix(e, "LC_ALL=") && !strings.HasPrefix(e, "LC_CTYPE=") {
				env = append(env, e)
			}
		}
		cmd.Env = env
	}
	return cmd.Run()
}

// osc52 is the escape that asks the terminal to put text on the clipboard
// (it works over ssh too, where the terminal allows it).
func osc52(text string) string {
	return "\x1b]52;c;" + base64.StdEncoding.EncodeToString([]byte(text)) + "\x07"
}

// startCopy is y on the report: the cursor's line's code, as on screen.
func (a *app) startCopy(pv *view) {
	n := pv.nodeAt(pv.cur)
	if n == nil {
		a.msg = page.MsgNoCode
		return
	}
	cs := page.ShownCodes(a.b.CodesOf(n, pv.showHidden), pv.open[n.Key])
	switch len(cs) {
	case 0:
		a.msg = page.MsgNoCode
	case 1:
		a.copyText(cs[0].Text)
	default:
		a.setCopying(cs)
	}
}

// setCopying waits for a letter for cs, each drawn where its piece is.
func (a *app) setCopying(cs []page.Code) {
	a.copying = cs
	a.copySpans, a.copyBlocks = map[*report.Node][]string{}, map[*report.Node]string{}
	for _, c := range cs {
		if c.Span < 0 {
			a.copyBlocks[c.Node] = c.Letter
			continue
		}
		ls := a.copySpans[c.Node]
		for len(ls) <= c.Span {
			ls = append(ls, "")
		}
		ls[c.Span] = c.Letter
		a.copySpans[c.Node] = ls
	}
}

// stopCopy leaves the wait for a letter.
func (a *app) stopCopy() {
	a.copying, a.copySpans, a.copyBlocks = nil, nil, nil
}

// handleCopy takes the key after y with more than one piece: its letter
// copies it; anything else leaves.
func (a *app) handleCopy(k key) {
	cs := a.copying
	a.stopCopy()
	if k.name != "" {
		return
	}
	if i := page.CodeIndex(k.r, cs); i >= 0 {
		a.copyText(cs[i].Text)
	}
}

// copyText puts text on the clipboard: OSC 52 to the terminal, and the
// system's own command, and says so. OSC 52 always goes, and the terminal
// that takes it has the text: a command that fails, takes too long or is
// not there is not a failure to copy.
func (a *app) copyText(text string) {
	out := a.t.out
	if out == nil {
		out = os.Stdout
	}
	fmt.Fprint(out, osc52(text))
	ctx, cancel := context.WithTimeout(context.Background(), clipTimeout)
	defer cancel()
	_ = clipboardWrite(ctx, text)
	a.msg = page.MsgCopied(text)
}

// copyLines replaces the hints while y waits: "esc やめる", then each
// piece's letter and its first line, on at most three lines; those that do
// not fit are counted in "… +N" (their letters still work).
func (a *app) copyLines() []string {
	room := a.room(0, nil)
	most := max(min(3, a.t.h/3), 1)
	var hs []hint
	for _, c := range a.copying {
		if c.Letter == "" {
			continue
		}
		hs = append(hs, hint{k: c.Letter, d: plainText(page.CodeTitle(c), "").trunc(24).plain()})
	}
	lay := func(k int) [][]hint {
		all := append([]hint{{k: "esc", d: "やめる"}}, hs[:k]...)
		if k < len(a.copying) {
			all = append(all, hint{k: "…", d: fmt.Sprintf("+%d", len(a.copying)-k)})
		}
		var out [][]hint
		var line []hint
		for _, h := range all {
			if len(line) > 0 && keyHints(append(line, h)).width() > room {
				out, line = append(out, line), nil
			}
			line = append(line, h)
		}
		return append(out, line)
	}
	ls := lay(len(hs))
	for k := len(hs) - 1; k >= 0 && len(ls) > most; k-- {
		ls = lay(k)
	}
	ls = ls[:min(len(ls), most)]
	out := make([]string, len(ls))
	for i, l := range ls {
		out[i] = a.compose(false, 0, nil, keyHints(l), nil)
	}
	return out
}

// copyMark is the letter drawn before a piece while y waits.
func copyMark(letter string) text { return plainText(letter, bold+cStructure) }
