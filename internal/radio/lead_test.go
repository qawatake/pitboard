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
		{"/x\x1b[99;69u", false},             // ctrl+c with Caps Lock on, kitty protocol
		{"/x\x1b[99;5:1u", false},            // ctrl+c, press event
		{"/x\x1b\x1b", false},                // Esc Esc empties the box
		{"/x\x1b[27u\x1b[27u", false},        // Esc Esc, kitty protocol
		{"!", true},
	} {
		var l lead
		l.feed([]byte(tc.keys))
		if got := l.command(); got != tc.command {
			t.Errorf("%q: command %v, want %v", tc.keys, got, tc.command)
		}
	}
}

func TestLeadAcrossReads(t *testing.T) {
	for _, tc := range []struct {
		name    string
		reads   []string
		command bool
	}{
		// The terminal's answer to XTVERSION ends with ST (ESC \): the \ is
		// not typing, and the ! after it starts the line.
		{"a DCS answer, then !", []string{"\x1bP>|xterm(1)\x1b\\", "!ls"}, true},
		{"an OSC answer, then /", []string{"\x1b]11;rgb:0/0/0\x1b\\", "/clear"}, true},
		// ESC O x (an arrow in application mode, F1-F4) is not typing.
		{"an arrow, then !", []string{"\x1bOD", "!ls"}, true},
		// A paste split right after its ESC: its end is still seen.
		{"a paste split at ESC", []string{"\x1b[200~text\x1b", "[201~\r", "!ls"}, true},
		{"Esc, Esc in two reads", []string{"/x", "\x1b", "\x1b"}, false},
		{"Esc, a terminal answer: not Esc Esc", []string{"!x", "\x1b", "\x1b[12;40R"}, true},
	} {
		var l lead
		for _, r := range tc.reads {
			l.feed([]byte(r))
		}
		if got := l.command(); got != tc.command {
			t.Errorf("%s: command %v, want %v", tc.name, got, tc.command)
		}
	}
}

func TestLeadEscKeeps(t *testing.T) {
	// Codex: Esc Esc does not empty the box, so / is still its first character.
	l := lead{escKeeps: true}
	l.feed([]byte("/x\x1b\x1b"))
	if !l.command() {
		t.Fatal("Esc Esc taken as emptying the box in Codex")
	}
	l.feed([]byte("\x03"))
	if l.command() {
		t.Fatal("ctrl+c did not empty the box")
	}
}
