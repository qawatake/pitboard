package page

import (
	"slices"
	"strings"
	"sync"
)

// The colors of code, apart from the palette: they say that a text is
// code, or what a piece of a command is, not something about the board.
// Those of a shell's Code block (lang="sh") follow Claude Code's code
// blocks, which use the terminal's own colors: a string red, a comment
// green, a builtin command cyan, a keyword or a command's option blue;
// everything else in the block is the normal color. A block that is
// neither a shell nor a diff is in one color, CodePlain (see CodeBase).
const (
	CodeInline  = "inline"  // an inline code span (`code`), whole, in any line
	CodeKeyword = "keyword" // a shell keyword (if, for, done) or a command's option (--in, -s)
	CodeBuiltin = "builtin" // a builtin command (cd, echo, export)
	CodeString  = "string"  // a quoted string ("答え", 'x')
	CodeComment = "comment" // a comment (# 札を付ける)
	CodePlain   = "plain"   // the whole text of a Code block that is neither a shell nor a diff
)

// CodeColors is every code color, in order (tests check both screens map
// each one).
var CodeColors = []string{CodeKeyword, CodeBuiltin, CodeString, CodeComment, CodeInline, CodePlain}

// CodeBase is the code color a Code block of language lang is drawn in as
// a whole: CodePlain, so that one sees where the code ends, or "" for a
// shell (CodeLines) and a diff (DiffColor), which have colors of their
// own.
func CodeBase(lang string) string {
	if lang == "diff" || isShell(lang) {
		return ""
	}
	return CodePlain
}

// CodeSpan is a run of a code line in one code color ("" for the normal
// color).
type CodeSpan struct {
	Text  string
	Color string `json:",omitempty"`
}

// ShellLangs are the lang values colored as a shell. Only the shell is
// colored: the board's code is almost all commands to run, and a lexer of
// our own for one language stays small (no dependency to trust or keep).
var ShellLangs = []string{"sh", "bash", "zsh", "shell"}

// CodeLines is each line of a Code block of language lang as runs of code
// colors, or nil when the block is not colored that way: no lang, "diff"
// (colored by DiffColor), or a lang not in ShellLangs. Joined, a line's
// runs are the line as written (when it is valid UTF-8: each invalid
// byte comes back as U+FFFD, as both screens draw it anyway). The same block is worked out once (see
// codeCache), so screens may ask for it on every draw.
func CodeLines(lang string, lines []string) [][]CodeSpan {
	if len(lines) == 0 || !isShell(lang) {
		return nil
	}
	key := strings.Join(lines, "\n")
	codeCache.Lock()
	got, ok := codeCache.m[key]
	codeCache.Unlock()
	if ok {
		return got
	}
	got = shellLines(lines)
	codeCache.Lock()
	if len(codeCache.m) >= codeCacheMax {
		codeCache.m = map[string][][]CodeSpan{} // a board holds far fewer
	}
	codeCache.m[key] = got
	codeCache.Unlock()
	return got
}

// isShell is whether lang, in any case, is one of ShellLangs.
func isShell(lang string) bool {
	return slices.Contains(ShellLangs, strings.ToLower(strings.TrimSpace(lang)))
}

// codeCache keeps the runs of the blocks worked out, by text (the
// languages colored are all the shell).
var codeCache = struct {
	sync.Mutex
	m map[string][][]CodeSpan
}{m: map[string][][]CodeSpan{}}

const codeCacheMax = 512

// shellKeywords are the words of the shell's grammar, colored where a
// command may start (and "in" after for, case and select).
var shellKeywords = wordSet("if then else elif fi case esac for select while until do done function time coproc ! { } [[ ]]")

// shellCommandNext are the keywords after which a command may start.
var shellCommandNext = wordSet("if then else elif do while until time ! { [[ coproc")

// shellBuiltins are bash's builtin commands, colored where a command
// starts.
var shellBuiltins = wordSet("alias bg bind break builtin caller cd command compgen complete compopt continue declare dirs disown echo enable eval exec exit export false fc fg getopts hash help history jobs kill let local logout mapfile popd printf pushd pwd read readarray readonly return set shift shopt source suspend test times trap true type typeset ulimit umask unalias unset wait . [")

func wordSet(s string) map[string]bool {
	m := map[string]bool{}
	for w := range strings.FieldsSeq(s) {
		m[w] = true
	}
	return m
}

// shellLines colors lines as a shell script, by a small lexer: quoted
// strings (which may go on over lines), comments (# where a word starts),
// keywords and builtins where a command starts, and options (a word
// starting with - and a letter or digit); a here-document's body is drawn
// as it is. It reads every rune once. Not read: nested $(...) quoting, a
// case pattern inside $(...) and the like, whose text is still drawn as
// written, perhaps in a color that does not fit.
func shellLines(lines []string) [][]CodeSpan {
	out := make([][]CodeSpan, len(lines))
	var (
		quote    rune   // the open quote (' or "), 0 outside one
		ansiC    bool   // the open quote is $'...', where \' does not end it
		test     bool   // inside [[ ... ]]
		cmd      = true // a command may start at the next word
		first    string // the current command's first word
		colored  bool
		wordFrom = true // the next rune starts a word
		// docs are the words that end the here-documents begun (<<EOF),
		// in order: their bodies start on the next line and are drawn
		// as they are, up to the line holding only the word.
		docs, pending []hereDoc // pending: begun on a command line not ended yet
		// outer holds, for each ( or $( open, the command's state before
		// it, taken back at its ): the word after $(date) is an argument.
		outer []opened
	)
	for li, line := range lines {
		if len(docs) > 0 && quote == 0 {
			end := line
			if docs[0].dash {
				end = strings.TrimLeft(line, "\t")
			}
			if end == docs[0].word {
				docs = docs[1:]
			}
			if line != "" {
				out[li] = []CodeSpan{{Text: line}}
			}
			continue
		}
		rs := []rune(line)
		// Runs as ranges of rs, made into text once at the end of the line
		// (adding to a run's text each time would copy it over and over).
		type run struct {
			from, to int
			color    string
		}
		var runs []run
		add := func(from, to int, color string) {
			if from >= to {
				return
			}
			colored = colored || color != ""
			if n := len(runs); n > 0 && runs[n-1].color == color && runs[n-1].to == from {
				runs[n-1].to = to
				return
			}
			runs = append(runs, run{from, to, color})
		}
		i := 0
		cont := false // the line ends in a backslash: the command goes on
		if quote == 0 {
			wordFrom = true
		}
		for i < len(rs) {
			r := rs[i]
			switch {
			case quote != 0:
				j := i
				for j < len(rs) && rs[j] != quote {
					if (quote == '"' || ansiC) && rs[j] == '\\' && j+1 < len(rs) {
						j++
					}
					j++
				}
				if j < len(rs) {
					j++ // the closing quote
					quote = 0
				}
				add(i, j, CodeString)
				i = j
			case r == ' ' || r == '\t':
				j := i
				for j < len(rs) && (rs[j] == ' ' || rs[j] == '\t') {
					j++
				}
				add(i, j, "")
				i, wordFrom = j, true
			case r == '#' && wordFrom:
				add(i, len(rs), CodeComment)
				i = len(rs)
			case r == '\'' || r == '"':
				quote = r
				ansiC = r == '\'' && i > 0 && rs[i-1] == '$' && (i < 2 || rs[i-2] != '\\')
				if wordFrom {
					cmd, wordFrom = false, false
				}
				add(i, i+1, CodeString)
				i++
			case r == '\\':
				if i+1 >= len(rs) {
					cont = true
					add(i, i+1, "")
					i++
					continue
				}
				add(i, i+2, "")
				i += 2
				if wordFrom {
					cmd, wordFrom = false, false
				}
			case r == '(':
				// A subshell or $(...): a command starts inside it.
				// (( or $(( is arithmetic: its << is a shift.
				arith := i > 0 && rs[i-1] == '(' || len(outer) > 0 && outer[len(outer)-1].arith
				outer = append(outer, opened{cmd, first, arith})
				add(i, i+1, "")
				i, wordFrom = i+1, true
				cmd, first = true, ""
			case r == ')':
				add(i, i+1, "")
				i, wordFrom = i+1, true
				if n := len(outer); n > 0 {
					cmd, first = outer[n-1].cmd, outer[n-1].first
					outer = outer[:n-1]
				} else {
					cmd, first = true, "" // a case pattern's a): a command follows
				}
			case strings.ContainsRune(";&|<>", r):
				j := i
				for j < len(rs) && strings.ContainsRune(";&|<>", rs[j]) {
					j++
				}
				if j < len(rs) && rs[j] == '-' && strings.HasSuffix(string(rs[i:j]), "<<") {
					j++ // <<- (tabs before the end word)
				}
				op := string(rs[i:j])
				add(i, j, "")
				i, wordFrom = j, true
				inArith := len(outer) > 0 && outer[len(outer)-1].arith
				if strings.Contains(op, "<<") && !strings.Contains(op, "<<<") && !inArith {
					if w := docWord(rs[j:]); w != "" {
						pending = append(pending, hereDoc{w, strings.HasSuffix(op, "-")})
					}
				}
				// A redirection (>, 2>&1, <) leaves the command as it was;
				// ; & | && || start a new one.
				if !strings.ContainsAny(op, "<>") {
					cmd, first = true, ""
				}
			default:
				j := i
				for j < len(rs) && !strings.ContainsRune(" \t'\"\\;&|()<>", rs[j]) {
					j++
				}
				w, from := string(rs[i:j]), i
				i = j
				if !wordFrom {
					add(from, j, "") // the rest of a word begun by a quote
					continue
				}
				wordFrom = false
				switch {
				case cmd && shellKeywords[w]:
					add(from, j, CodeKeyword)
					cmd = shellCommandNext[w]
					test = test || w == "[["
					if w == "for" || w == "case" || w == "select" {
						first = w
					}
				case cmd && shellBuiltins[w]:
					add(from, j, CodeBuiltin)
					cmd, first = false, w
				case cmd && isAssignment(w):
					add(from, j, "") // VAR=x cmd: the command comes after
				case cmd && isOption(w): // [[ -f x ]]
					add(from, j, CodeKeyword)
					cmd = false
				case cmd:
					add(from, j, "")
					cmd, first = false, w
				case w == "]]" && test: // closes [[
					test = false
					add(from, j, CodeKeyword)
				case w == "in" && (first == "for" || first == "case" || first == "select"):
					add(from, j, CodeKeyword)
					first = ""
				case isOption(w):
					add(from, j, CodeKeyword)
				default:
					add(from, j, "")
				}
			}
		}
		if quote == 0 && !cont {
			cmd, first = true, ""
		}
		if quote == 0 && !cont {
			docs, pending = append(docs, pending...), nil // bodies start on the next line
		}
		if len(runs) > 0 {
			spans := make([]CodeSpan, len(runs))
			for k, r := range runs {
				spans[k] = CodeSpan{Text: string(rs[r.from:r.to]), Color: r.color}
			}
			out[li] = spans
		}
	}
	if !colored {
		return nil
	}
	return out
}

// opened is a ( or $( open: the command's state before it, and whether
// it is arithmetic ((( or $(( and what they hold).
type opened struct {
	cmd   bool
	first string
	arith bool
}

// hereDoc is a here-document begun: the word that ends it, and whether
// tabs may come before that word (<<-).
type hereDoc struct {
	word string
	dash bool
}

// docWord is the word that ends a here-document, read from what follows
// its << (or <<-): spaces, then the word with its quotes taken off
// (<<'EOF', <<"E O F", <<\EOF). "" if there is none or it cannot start a
// word that ends one (<< 3 and <<= are shifts).
func docWord(rs []rune) string {
	i := 0
	for i < len(rs) && (rs[i] == ' ' || rs[i] == '\t') {
		i++
	}
	if i >= len(rs) {
		return ""
	}
	if c := rs[i]; !(c == '_' || c == '\'' || c == '"' || c == '\\' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') {
		return ""
	}
	var b strings.Builder
	var q rune
	for ; i < len(rs); i++ {
		c := rs[i]
		switch {
		case q != 0 && c == q:
			q = 0
		case q != 0:
			b.WriteRune(c)
		case c == '\'' || c == '"':
			q = c
		case c == '\\':
		case strings.ContainsRune(" \t;&|()<>", c):
			return b.String()
		default:
			b.WriteRune(c)
		}
	}
	return b.String()
}

// isAssignment is whether w starts with NAME= (a variable set for the
// command after it).
func isAssignment(w string) bool {
	eq := strings.IndexByte(w, '=')
	if eq <= 0 {
		return false
	}
	for k, c := range w[:eq] {
		if !(c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || k > 0 && c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}

// isOption is whether a word of a command is an option (-s, --in,
// --done=x, -1); a lone "-" or "--" is not.
func isOption(w string) bool {
	if len(w) < 2 || w[0] != '-' {
		return false
	}
	c := w[1]
	if c == '-' {
		if len(w) < 3 {
			return false // "--" ends the options
		}
		c = w[2]
	}
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}
