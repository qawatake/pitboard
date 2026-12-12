package radio

import "testing"

func TestLeadCommand(t *testing.T) {
	for _, tc := range []struct {
		keys    string
		command bool
	}{
		{"", false},
		{"!", true},
		{"!ls", true},
		{"/help ", true},
		{"hello /x", false},
		{"!ls\r", false},       // run: the box is empty again
		{"!\x7f", false},       // taken back
		{"/x\x03", false},      // ctrl+c
		{"/x\x15", false},      // ctrl+u
		{"!ls \\\rmore", true}, // backslash, Enter: a new line, still the same line
		{"\x1bi", false},       // vim: Esc, then i
		{"\x1b[A", false},      // ↑: not seen (a guess from keys only)
		{"\x1b]11;rgb:0000/0000/0000\x07", false},
		{"\x1b[200~/usr/bin\x1b[201~", true}, // a pasted path
		{"\x1b[200~a\rb\x1b[201~", false},    // a paste's newline does not empty the box
		{"!x\x1b[99;5u", false},              // ctrl+c, kitty protocol
		{"/x\x1b[13u", false},                // enter, kitty protocol
	} {
		var l lead
		l.feed([]byte(tc.keys))
		if got := l.command(); got != tc.command {
			t.Errorf("%q: command %v, want %v", tc.keys, got, tc.command)
		}
	}
}
