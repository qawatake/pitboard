package viewer

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/qawatake/pitboard/internal/board"
	"github.com/qawatake/pitboard/internal/page"
)

// ---- the screens l cycles through ----

// The screens, in the order l (and tab) goes through them: the report,
// then the comments, then the report again.
const (
	viewReport = iota
	viewComments
	nViews
)

// nextView goes to the next screen. The report's cursor, scroll and folds
// stay as they are, for coming back.
func (a *app) nextView() {
	a.view = (a.view + 1) % nViews
	if a.view == viewComments {
		a.lfollow = true
	} else {
		a.top().follow = true
	}
}

// onComments says whether the comments screen is shown.
func (a *app) onComments() bool { return a.view == viewComments }

// ---- the comments screen ----

// commentBodyRows is how many rows a comment's text takes at most on the
// comments screen (enter opens it whole).
const commentBodyRows = 2

// listed is the comments in the order the screen shows them: those the AI
// has not finished (newest first), then those finished (most recently
// settled first), as the browser's panel. While the screen is narrowed
// (/), only those with the words.
func (a *app) listed() []*board.Thought { return a.b.FoundIn(a.find) }

// headed is a line with a faint head word ("行: ", "対応: ") and the
// rest in the normal color.
func headed(head, s string) text {
	return append(plainText(head, dim), plainText(s, "")...)
}

// thoughtDetails is what an opened comment shows: the line it was written
// on (and its title then), the whole text, and what the AI did with it.
func (a *app) thoughtDetails(t *board.Thought, ind int) []row {
	var rows []row
	if about := a.b.About(t); about != "" {
		head := len([]rune("行: "))
		rows = append(rows, a.para(ind, marked(headed("行: ", about), head, a.b.AboutHits(t, a.find)))...)
	}
	for _, l := range strings.Split(strings.TrimSpace(t.Text), "\n") {
		rows = append(rows, a.para(ind, a.highlight(withImages(l, ""), 0))...)
	}
	if t.SettledState != "" {
		for i, l := range strings.Split(strings.TrimSpace(t.Settled), "\n") {
			if i == 0 {
				h := settleHead(t.SettledState)
				rows = append(rows, a.para(ind, a.highlight(headed(h, l), len([]rune(h))))...)
			} else {
				rows = append(rows, a.para(ind, a.highlight(plainText(l, ""), 0))...)
			}
		}
		for i, an := range a.b.Answers(t) {
			rows = append(rows, a.para(ind, append(plainText(strconv.Itoa(i+1)+" ", dim), plainText(page.AnswerArrow+an.Title, cStructure)...))...)
		}
	} else {
		rows = append(rows, a.para(ind, plainText(a.b.ThoughtNote(t), dim))...)
	}
	return rows
}

func (a *app) listCur() *board.Thought {
	ts := a.listed()
	for _, t := range ts {
		if t.N == a.lcur {
			return t
		}
	}
	if len(ts) > 0 {
		a.lcur = ts[0].N
		return ts[0]
	}
	return nil
}

// aboutLine is the faint line under a comment, in w cells: the title of the
// line it is about (← title; (宛先なし) for none, (報告にもうない行) for
// one gone), and the first line of what the AI wrote on it, if it did.
// While searching, the words found are marked; a word found only further
// on in what the AI wrote brings the line that holds it in place of the
// first (its head cut with … when the word would be past the end).
func (a *app) aboutLine(t *board.Thought, w int) text {
	about := plainText("(宛先なし)", dim)
	if s := a.b.About(t); s != "" {
		about = marked(plainText("← "+s, dim), 2, a.b.AboutHits(t, a.find))
	}
	out := about
	if t.SettledState != "" {
		lines := strings.Split(strings.TrimSpace(t.Settled), "\n")
		i := a.b.SettledLine(t, a.find)
		head := plainText("   "+settleHead(t.SettledState), dim)
		l := a.highlight(plainText(lines[i], ""), 0)
		if i > 0 {
			// Where the word is must be seen: past the end of the row, the
			// line's head gives way.
			if hs := page.Hits(l.plain(), a.find); len(hs) > 0 {
				end := about.width() + head.width() + l[:min(hs[0][1], len(l))].width()
				if cut := min(max(hs[0][0]-4, 1), len(l)); end > w-1 {
					l = append(plainText("…", ""), l[cut:]...)
				}
			}
		}
		out = append(append(out, head...), l...)
		if as := a.b.Answers(t); len(as) > 0 {
			out = append(out, plainText("  "+answersBrief(as), cStructure)...)
		}
	}
	return out.trunc(w)
}

// listRows is the comments screen: after the top row (where the counts
// go, as on the report), each comment in two rows — its state in a column
// of its own, its number and text (two rows at most), then faintly the
// line it is about and the first line of what the AI wrote. Those finished
// come under a rule. enter opens a comment: its whole text and what the AI
// wrote in full.
func (a *app) listRows() []row {
	rows := []row{{}}
	ts := a.listed()
	if len(ts) == 0 && a.find != "" && len(a.b.Pending()) > 0 {
		return append(rows, a.para(0, plainText(page.MsgNoFound, dim))...)
	}
	if len(ts) == 0 {
		return append(rows, a.para(0, plainText("コメントはまだありません。m で書けます", dim))...)
	}
	cur := a.listCur()
	// The columns: the state words, then the numbers, each as wide as the
	// widest.
	sw, nw := 0, 0
	for _, t := range ts {
		w, _ := a.statusOf(t)
		sw = max(sw, width(w))
		nw = max(nw, len(fmt.Sprint(t.N)))
	}
	a.lends = map[int]int{}
	ruled := false
	for _, t := range ts {
		if t.Finished() && !ruled {
			ruled = true
			rows = append(rows, row{line: a.compose(false, 0, plainText("─ 済んだもの ─", dim), nil, nil)})
		}
		word, color := a.statusOf(t)
		prefix := plainText(word, color)
		prefix = append(prefix, plainText(strings.Repeat(" ", sw-width(word)+2), "")...)
		prefix = append(prefix, plainText(fmt.Sprintf("%*d  ", nw, t.N), dim)...)
		extra := max(prefix.width()-markW, 0)
		base := ""
		if t.Finished() {
			base = dim
		}
		body := a.highlight(withImages(strings.Join(strings.Fields(t.Text), " "), base), 0).capped(4 * a.textWidth())
		rows = append(rows, a.titled(t == cur, 0, extra, prefix, body, nil, commentBodyRows)...)
		if a.lopen[t.N] {
			rows = append(rows, a.thoughtDetails(t, extra)...)
		} else {
			rows = append(rows, row{line: a.compose(false, extra, nil, a.aboutLine(t, a.room(extra, nil)), nil), cont: true})
		}
		a.lends[t.N] = len(rows)
		if a.lopen[t.N] {
			rows = append(rows, row{})
		}
	}
	return rows
}

// goToComment goes from the comments screen to the line comment t is on:
// back to the report, the Folds around the line open, the cursor on it.
// A comment on no line, on a line gone from the report, or on one hidden
// (while hidden lines are not shown) stays, and says why.
func (a *app) goToComment(t *board.Thought) {
	pv := a.top()
	if msg := a.b.CommentGoRefusal(t, pv.showHidden); msg != "" {
		a.msg = msg
		return
	}
	a.followLink(pv, page.Link{Target: t.ID})
	a.view = viewReport
}

// canGo says whether o takes comment t to its line.
func (a *app) canGo(t *board.Thought) bool {
	return t != nil && a.b.CommentGoRefusal(t, a.top().showHidden) == ""
}

// answersBrief is the rows the AI wrote for a comment, on one line: the
// first one's title, and how many more.
func answersBrief(as []page.Answer) string {
	s := page.AnswerArrow + as[0].Title
	if len(as) > 1 {
		s += fmt.Sprintf(" ほか %d", len(as)-1)
	}
	return s
}
