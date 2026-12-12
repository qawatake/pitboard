package radio

// lead follows the person's keys on their way to the AI to tell how the
// line in its input box starts: typed after "!" (Claude Code's shell
// mode) or "/" (a command), the board's line would be run as a shell
// command or taken as the command's arguments. It keeps the first
// character typed since the box was last emptied (Enter, ctrl+c, ctrl+u)
// and how many are typed since; escape sequences (arrow keys, the
// terminal's answers to the AI's queries) are not typing, a bracketed
// paste is.
//
// It is a guess from the keys alone, made for those two characters only:
// a past command brought back with ↑ is not seen.
type lead struct {
	first byte // the first character typed (its first byte)
	n     int  // characters typed since the box was emptied
	state int  // where in an escape sequence the last byte left off
	paste bool // inside a bracketed paste
	slash bool // the last character typed was a backslash
	seq   []byte
}

const (
	lNormal = iota
	lEsc    // after ESC
	lCSI    // after ESC [
	lString // inside OSC / DCS / APC, until BEL or ESC
)

// command says whether the box starts with "!" or "/".
func (l *lead) command() bool { return l.n > 0 && (l.first == '!' || l.first == '/') }

func (l *lead) feed(b []byte) {
	for _, c := range b {
		switch l.state {
		case lEsc:
			switch c {
			case '[':
				l.state, l.seq = lCSI, l.seq[:0]
			case ']', 'P', '_', '^', 'X':
				l.state = lString
			default:
				l.state = lNormal // alt+key, SS3 (ESC O x: x is taken as typed, harmless)
			}
		case lCSI:
			if c >= 0x40 && c <= 0x7e {
				l.state = lNormal
				l.csi(string(l.seq), c)
			} else {
				l.seq = append(l.seq, c)
			}
		case lString:
			if c == 0x07 || c == 0x1b {
				l.state = lNormal // BEL, or ESC of ST (its \ is taken as typed, harmless)
			}
		default:
			l.key(c)
		}
	}
	if l.state == lEsc {
		l.state = lNormal // a lone Esc
	}
}

func (l *lead) key(c byte) {
	slash := l.slash
	l.slash = c == '\\' && !l.paste
	switch {
	case c == 0x1b:
		l.state = lEsc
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
		switch params {
		case "13", "13;1", "99;5", "117;5": // enter, ctrl+c, ctrl+u
			l.n = 0
		case "127", "127;1":
			l.n = max(l.n-1, 0)
		}
	}
}
