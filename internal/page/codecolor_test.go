package page

import (
	"fmt"
	"strings"
	"testing"
)

// joined is a line's runs as one string.
func joined(l []CodeSpan) string {
	var b strings.Builder
	for _, sp := range l {
		b.WriteString(sp.Text)
	}
	return b.String()
}

// show is a line's runs as text, each colored run in [color:text].
func show(l []CodeSpan) string {
	var b strings.Builder
	for _, sp := range l {
		if sp.Color == "" {
			b.WriteString(sp.Text)
		} else {
			fmt.Fprintf(&b, "[%s:%s]", sp.Color, sp.Text)
		}
	}
	return b.String()
}

// A shell block is colored as Claude Code colors one: strings red,
// comments green, a builtin cyan, keywords and options blue; the rest
// plain. Its runs are its lines as written.
func TestCodeLinesShell(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{`pitboard -s ID new a-ans "答えの 1 行" --in "For you"   # 答えの行 Y を作る`,
			`pitboard [keyword:-s] ID new a-ans [string:"答えの 1 行"] [keyword:--in] [string:"For you"]   [comment:# 答えの行 Y を作る]`},
		// set is a builtin only where a command starts.
		{`pitboard -s ID set c-plan --add "- 直した所"`, `pitboard [keyword:-s] ID set c-plan [keyword:--add] [string:"- 直した所"]`},
		{`set -e; cd "$dir" && echo 'a # b' | grep -v x`, `[builtin:set] [keyword:-e]; [builtin:cd] [string:"$dir"] && [builtin:echo] [string:'a # b'] | grep [keyword:-v] x`},
		{`for f in *.go; do gofmt -l "$f"; done`, `[keyword:for] f [keyword:in] *.go; [keyword:do] gofmt [keyword:-l] [string:"$f"]; [keyword:done]`},
		{`if [[ -f x ]]; then echo ok; fi`, `[keyword:if] [keyword:[[] [keyword:-f] x [keyword:]]]; [keyword:then] [builtin:echo] ok; [keyword:fi]`},
		{`GOFLAGS=-x go test ./... 2>&1 | tail -3`, `GOFLAGS=-x go test ./... 2>&1 | tail [keyword:-3]`},
		{`x=-1 a#b echo \"no string\" -- -`, `x=-1 a#b echo \"no string\" -- -`},
		{`--add="- x" ok`, `[keyword:--add=][string:"- x"] ok`},
		{`echo "it's" # c`, `[builtin:echo] [string:"it's"] [comment:# c]`},
		{`echo "a \"q\" b"`, `[builtin:echo] [string:"a \"q\" b"]`},
		{`echo $'a\'b' c`, `[builtin:echo] $[string:'a\'b'] c`},
		{`echo 'a\' b`, `[builtin:echo] [string:'a\'] b`},
		{`echo } ]]`, `[builtin:echo] } ]]`},
		// After $(...) the command goes on: set and done are arguments.
		{`pitboard -s $(cat id) set c-plan`, `pitboard [keyword:-s] $(cat id) set c-plan`},
		{`echo $(date) done`, `[builtin:echo] $(date) done`},
		{`x=$(pwd) cd "$x"`, `x=$([builtin:pwd]) [builtin:cd] [string:"$x"]`},
		{`(cd x && make) && echo ok`, `([builtin:cd] x && make) && [builtin:echo] ok`},
		{`echo $(( 1 + 2 )) set`, `[builtin:echo] $(( 1 + 2 )) set`},
		{`case $x in a) cd /;; esac`, `[keyword:case] $x [keyword:in] a) [builtin:cd] /;; [keyword:esac]`},
		// An escaped $ does not make the quote $'...'.
		{`echo \$'a\' b`, `[builtin:echo] \$[string:'a\'] b`},
	} {
		got := CodeLines("sh", []string{c.in})
		if got == nil {
			if c.in != c.want {
				t.Errorf("%q: not colored, want %s", c.in, c.want)
			}
			continue
		}
		if joined(got[0]) != c.in {
			t.Errorf("runs %q are not the line %q", got[0], c.in)
		}
		if s := show(got[0]); s != c.want {
			t.Errorf("%q:\n got %s\nwant %s", c.in, s, c.want)
		}
	}
}

// A quote goes on over lines, and a backslash at the end of a line goes
// on with the same command; a new line starts a new command.
func TestCodeLinesShellLines(t *testing.T) {
	lines := []string{
		`echo "one`,
		`two" three`,
		`pitboard -s ID \`,
		`  set x`,
		"",
		"\tset -u",
	}
	got := CodeLines("bash", lines)
	want := []string{
		`[builtin:echo] [string:"one]`,
		`[string:two"] three`,
		`pitboard [keyword:-s] ID \`,
		`  set x`,
		``,
		"\t[builtin:set] [keyword:-u]",
	}
	if len(got) != len(lines) {
		t.Fatalf("got %d lines: %q", len(got), got)
	}
	for i := range lines {
		if joined(got[i]) != lines[i] {
			t.Errorf("line %d: runs %q are not %q", i, got[i], lines[i])
		}
		if s := show(got[i]); s != want[i] {
			t.Errorf("line %d:\n got %s\nwant %s", i, s, want[i])
		}
	}
}

// A here-document's body is drawn as it is, quotes and all, and the
// lines after its end word are colored again.
func TestCodeLinesShellHeredoc(t *testing.T) {
	lines := []string{
		`cat <<'EOF' > note.txt # write it`,
		`don't "stop"`,
		`EOF`,
		`echo hi`,
		"cat <<-END; cat <<X",
		"\tit's",
		"\tEND",
		`a'b`,
		`X`,
		`cat <<< 'here' # string`,
		`echo "$(cat <<EOF`,
		`it's`,
		`EOF`,
		`)" done`,
	}
	want := []string{
		`cat <<[string:'EOF'] > note.txt [comment:# write it]`,
		`don't "stop"`,
		`EOF`,
		`[builtin:echo] hi`,
		"cat <<-END; cat <<X",
		"\tit's",
		"\tEND",
		`a'b`,
		`X`,
		`cat <<< [string:'here'] [comment:# string]`,
		`[builtin:echo] [string:"$(cat <<EOF]`,
		`[string:it's]`,
		`[string:EOF]`,
		`[string:)"] done`,
	}
	got := CodeLines("sh", lines)
	for i := range lines {
		if joined(got[i]) != lines[i] {
			t.Errorf("line %d: runs %q are not %q", i, got[i], lines[i])
		}
		if s := show(got[i]); s != want[i] {
			t.Errorf("line %d:\n got %s\nwant %s", i, s, want[i])
		}
	}
}

// A << in arithmetic is a shift, not a here-document; a tab before the
// end word counts only after <<-; the end word may be quoted with spaces;
// after a line ending in a backslash the command goes on before the body.
func TestCodeLinesShellHeredocEdges(t *testing.T) {
	for _, c := range []struct{ in, want []string }{
		{[]string{`echo $((1 << 3))`, `echo 'x'`}, []string{`[builtin:echo] $((1 << 3))`, `[builtin:echo] [string:'x']`}},
		{[]string{`x=$((a<<b))`, `(( n <<= 1 ))`, `echo 'x'`}, []string{`x=$((a<<b))`, `(( n <<= 1 ))`, `[builtin:echo] [string:'x']`}},
		{[]string{`cat <<EOF`, "\tEOF", `it's`, `EOF`, `echo 'x'`}, []string{`cat <<EOF`, "\tEOF", `it's`, `EOF`, `[builtin:echo] [string:'x']`}},
		{[]string{`cat <<'E O F'`, `it's`, `E O F`, `echo 'x'`}, []string{`cat <<[string:'E O F']`, `it's`, `E O F`, `[builtin:echo] [string:'x']`}},
		{[]string{`cat <<EOF \`, `  | grep -v x`, `it's`, `EOF`, `echo 'x'`}, []string{`cat <<EOF \`, `  | grep [keyword:-v] x`, `it's`, `EOF`, `[builtin:echo] [string:'x']`}},
	} {
		got := CodeLines("sh", c.in)
		for i := range c.in {
			if joined(got[i]) != c.in[i] {
				t.Errorf("%q line %d: runs %q are not the line", c.in, i, got[i])
			}
			if s := show(got[i]); s != c.want[i] {
				t.Errorf("%q line %d:\n got %s\nwant %s", c.in, i, s, c.want[i])
			}
		}
	}
}

// No lang, a diff (colored by DiffColor) and any other language are not
// colored this way; nor a shell block with nothing to color. The shell's
// names are taken in any case.
func TestCodeLinesNone(t *testing.T) {
	for _, lang := range []string{"", "diff", "DIFF", "go", "go.mod", "console", "text"} {
		if got := CodeLines(lang, []string{"echo 'x' # y", "+a"}); got != nil {
			t.Errorf("lang %q colored: %q", lang, got)
		}
	}
	if got := CodeLines("sh", []string{"ls x", "make"}); got != nil {
		t.Errorf("a block with nothing to color: %q", got)
	}
	if got := CodeLines("sh", nil); got != nil {
		t.Errorf("an empty block colored: %q", got)
	}
	for _, lang := range append([]string{"SH", " Bash "}, ShellLangs...) {
		if CodeLines(lang, []string{"echo x"}) == nil {
			t.Errorf("lang %q not colored", lang)
		}
	}
}

// A block that is neither a shell (nothing to color in it or not) nor a
// diff is in one color as a whole.
func TestCodeBase(t *testing.T) {
	for _, lang := range append([]string{"diff", "SH", " Bash "}, ShellLangs...) {
		if got := CodeBase(lang); got != "" {
			t.Errorf("lang %q: %q, want its own colors", lang, got)
		}
	}
	for _, lang := range []string{"", "go", "console", "text"} {
		if got := CodeBase(lang); got != CodePlain {
			t.Errorf("lang %q: %q, want %q", lang, got, CodePlain)
		}
	}
}

// Every code color is a name of its own, not one of the palette's.
func TestCodeColorsApart(t *testing.T) {
	for _, c := range CodeColors {
		for _, p := range Palette {
			if c == p.Name {
				t.Errorf("code color %q is a palette name", c)
			}
		}
	}
}

// The runs of a block are worked out once: the second ask is the same.
func TestCodeLinesCached(t *testing.T) {
	lines := []string{`echo "cached"`}
	a := CodeLines("bash", lines)
	b := CodeLines("bash", lines)
	if a == nil || &a[0] != &b[0] {
		t.Errorf("not cached: %p %p", a, b)
	}
}

// A large block is worked out in one pass (no backtracking): far under a
// frame's time even the first time.
// A very long line is worked out in time linear in its length.
func BenchmarkCodeLinesLongLine(b *testing.B) {
	line := strings.Repeat("abc ", 60000)
	for b.Loop() {
		shellLines([]string{line})
	}
}

func BenchmarkCodeLinesLarge(b *testing.B) {
	lines := make([]string, 3000)
	for i := range lines {
		lines[i] = fmt.Sprintf(`pitboard -s ID new a-%d "答えの %d 行" --in "For you"   # 答えの行を作る`, i, i)
	}
	for b.Loop() {
		shellLines(lines)
	}
}
