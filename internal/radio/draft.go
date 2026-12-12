package radio

// draft follows the person's keys on their way to the AI, to tell whether
// they have something typed in its input box that is not submitted yet:
// typing the board's line then would join it to their draft (and submit
// it). It counts the characters typed since the last Enter; ctrl+c and
// ctrl+u empty the box, backspace takes one back. Escape sequences (arrow
// keys, the terminal's answers to the AI's queries) are not typing; a
// bracketed paste is.
//
// It is a guess from the keys alone: a menu answered with a digit counts
// as typing until the Enter that confirms it.
type draft struct {
	n      int    // characters typed since the input box was last emptied
	state  int    // where in an escape sequence the last byte left off
	seq    []byte // the CSI parameters read so far
	paste  bool   // inside a bracketed paste
	esc    bool   // the last key was a lone Esc
	bslash bool   // the last character typed was a backslash
}

const (
	dNormal    = iota
	dEsc       // after ESC
	dCSI       // after ESC [
	dString    // inside OSC / DCS / APC / PM / SOS, until BEL or ST
	dStringEsc // ESC inside a string (ST is ESC \)
	dSS3       // after ESC O: one more byte
)

func (d *draft) busy() bool { return d.n > 0 }

// feed reads one read's worth of keys. A sequence is taken to arrive in
// one read (a terminal writes each at once); one left open at the end of a
// read was the person's own keys: a lone Esc, then what they typed.
func (d *draft) feed(b []byte) {
	d.read(b)
	switch d.state {
	case dEsc:
		d.state = dNormal
		if d.esc {
			d.n = 0 // Esc Esc empties the input box (Claude Code)
		}
		d.esc = !d.esc
		return
	case dString, dStringEsc, dSS3, dCSI:
		d.state = dNormal
	}
	d.esc = false
}

func (d *draft) read(b []byte) {
	for _, c := range b {
		switch d.state {
		case dEsc:
			switch c {
			case '[':
				d.state, d.seq = dCSI, d.seq[:0]
			case ']', 'P', '_', '^', 'X':
				d.state = dString
			case 'O':
				d.state = dSS3
			default:
				d.state = dNormal // alt+key
			}
			continue
		case dCSI:
			if c >= 0x40 && c <= 0x7e {
				d.state = dNormal
				d.csi(string(d.seq), c)
			} else {
				d.seq = append(d.seq, c)
			}
			continue
		case dString:
			if c == 0x07 {
				d.state = dNormal
			} else if c == 0x1b {
				d.state = dStringEsc
			}
			continue
		case dStringEsc:
			if c == '\\' {
				d.state = dNormal
			} else {
				d.state = dString
			}
			continue
		case dSS3:
			d.state = dNormal
			continue
		}
		prevBslash := d.bslash
		d.bslash = c == '\\' && !d.paste
		switch {
		case c == 0x1b:
			d.state = dEsc
		case d.paste:
			d.n++
		case c == '\n':
			d.n++ // ctrl+j: a new line in the box, not a submit
		case c == '\r' && prevBslash:
			d.n++ // backslash, Enter: a new line (Claude Code)
		case c == '\r' || c == 0x03 || c == 0x15:
			d.n = 0
		case c == 0x7f || c == 0x08:
			if d.n > 0 {
				d.n--
			}
		case c >= 0x20 && (c < 0x80 || c >= 0xc0):
			// A character (a UTF-8 lead byte, not its continuation bytes).
			d.n++
		}
	}
}

// csi reads a finished CSI sequence: bracketed paste marks, and keys sent
// with the kitty keyboard protocol (CSI code ; mods u) that empty the box
// or submit it.
func (d *draft) csi(params string, final byte) {
	switch {
	case (final == 'A' || final == 'B') && !d.paste:
		// ↑ ↓ may bring back an earlier message into the box: unknown,
		// taken as a draft until Enter.
		d.n = max(d.n, 1)
	case final == '~' && params == "200":
		d.paste = true
	case final == '~' && params == "201":
		d.paste = false
	case final == 'u':
		switch params {
		case "13", "13;1": // enter
			d.n = 0
		case "99;5", "117;5": // ctrl+c, ctrl+u
			d.n = 0
		case "127", "127;1":
			if d.n > 0 {
				d.n--
			}
		}
	}
}
