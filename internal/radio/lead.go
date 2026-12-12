package radio

import (
	"strconv"
	"strings"
)

// lead follows the person's keys on their way to the AI to tell how the
// line in its input box starts: typed after "!" (Claude Code's shell
// mode) or "/" (a command), the board's line would be run as a shell
// command or taken as the command's arguments. It keeps the first
// character typed since the box was last emptied (Enter, ctrl+c, ctrl+u,
// Esc Esc, the radio's own Enter) and how many are typed since; escape
// sequences (arrow keys, the terminal's answers to the AI's queries) are
// not typing, a bracketed paste is.
//
// It is a guess from the keys alone, made for those two characters only.
// Not seen: a past command brought back with ↑ or ctrl+r; a box emptied
// in other ways (ctrl+w, vim's dd) before ! is typed; an Enter that
// answered a dialog, taken as emptying the box.
type lead struct {
	first byte // the first character typed (its first byte)
	n     int  // characters typed since the box was emptied
	state int  // where in an escape sequence the last byte left off
	paste bool // inside a bracketed paste
	slash bool // the last character typed was a backslash
	esc   bool // the last key was a lone Esc: Esc Esc empties the box (Claude Code)
	// escKeeps: Esc Esc leaves the box as it is (Codex: it goes back to
	// an earlier message to edit, the draft stays).
	escKeeps bool
	seq      []byte
}

const (
	lNormal    = iota
	lEsc       // after ESC
	lCSI       // after ESC [
	lSS3       // after ESC O: one more byte, a key (not typing)
	lString    // inside OSC / DCS / APC, until BEL or ST
	lStringEsc // ESC inside a string: ST is ESC \
)

// command says whether the box starts with "!" or "/".
func (l *lead) command() bool { return l.n > 0 && (l.first == '!' || l.first == '/') }

func (l *lead) feed(b []byte) {
	for _, c := range b {
		switch l.state {
		case lEsc:
			l.afterEsc(c)
		case lCSI:
			if c >= 0x40 && c <= 0x7e {
				l.state = lNormal
				l.csi(string(l.seq), c)
			} else {
				l.seq = append(l.seq, c)
			}
		case lSS3:
			l.state = lNormal
		case lString:
			if c == 0x07 {
				l.state = lNormal
			} else if c == 0x1b {
				l.state = lStringEsc
			}
		case lStringEsc:
			if c == '\\' {
				l.state = lNormal // ST
			} else {
				l.afterEsc(c) // the string ended without ST
			}
		default:
			l.key(c)
		}
	}
	if l.state == lEsc && !l.paste {
		// A sequence comes whole in one read: an ESC left open is the
		// Esc key. (Inside a paste, a read may end anywhere.)
		l.state = lNormal
		l.escKey()
	}
}

// escKey takes a press of Esc: twice in a row empties the box, unless
// escKeeps.
func (l *lead) escKey() {
	if l.esc && !l.escKeeps {
		l.n = 0
	}
	l.esc = !l.esc
}

// afterEsc reads the byte after an ESC.
func (l *lead) afterEsc(c byte) {
	l.state = lNormal
	switch c {
	case '[':
		l.state, l.seq = lCSI, l.seq[:0]
	case 'O':
		l.state = lSS3
	case ']', 'P', '_', '^', 'X':
		l.state = lString
	case 0x1b:
		l.escKey()
		l.state = lEsc // the second ESC: alone, or the start of a sequence
	default:
		l.esc = false // alt+key, or Esc then a key in one read: not typing
	}
}

func (l *lead) key(c byte) {
	slash := l.slash
	l.slash = c == '\\' && !l.paste
	if c == 0x1b {
		l.state = lEsc
		return
	}
	l.esc = false
	switch {
	case c == '\r' && slash:
		// backslash, Enter: a new line in the box (Claude Code)
	case !l.paste && (c == '\r' || c == 0x03 || c == 0x15):
		l.n = 0 // Enter, ctrl+c, ctrl+u
	case c == 0x7f || c == 0x08:
		l.n = max(l.n-1, 0)
	case c >= 0x20 && (c < 0x80 || c >= 0xc0): // a character (a UTF-8 lead byte)
		if l.n == 0 {
			l.first = c
		}
		l.n++
	}
}

// csi reads a finished CSI sequence: bracketed paste marks, and keys sent
// with the kitty keyboard protocol (CSI code ; mods u) that empty the box.
func (l *lead) csi(params string, final byte) {
	switch {
	case final == '~' && params == "200":
		l.paste = true
	case final == '~' && params == "201":
		l.paste = false
	case final == 'u':
		code, mods := kittyKey(params)
		const shift, ctrl = 1, 4
		switch {
		case code == 27 && mods&^shift == 0: // Esc
			l.escKey()
			return
		case code == 13 && mods == 0, // enter
			(code == 99 || code == 117) && mods == ctrl: // ctrl+c, ctrl+u
			l.n = 0
		case code == 127 && mods == 0:
			l.n = max(l.n-1, 0)
		}
		l.esc = false
	}
}

// kittyKey reads "code[:alternates];mods[:event][;text]": the key's code
// and its modifier bits, Caps Lock and Num Lock dropped.
func kittyKey(params string) (code, mods int) {
	fields := strings.Split(params, ";")
	code, _ = strconv.Atoi(strings.SplitN(fields[0], ":", 2)[0])
	m := 1
	if len(fields) > 1 {
		if v, err := strconv.Atoi(strings.SplitN(fields[1], ":", 2)[0]); err == nil {
			m = v
		}
	}
	const capsLock, numLock = 64, 128
	return code, (m - 1) &^ (capsLock | numLock)
}
