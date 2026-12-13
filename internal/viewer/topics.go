package viewer

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/qawatake/pitboard/internal/board"
	"github.com/qawatake/pitboard/internal/page"
	"github.com/qawatake/pitboard/internal/radio"
)

// Keep a snapshot while the person chooses. A new agent must never move
// another topic under the cursor, even between a key press and dispatch.
type topicList struct {
	rows      []topicRow
	cur       int
	pending   <-chan map[string]radio.Session
	nextCheck time.Time
}

type topicRow struct {
	session radio.Session
	status  string
}

func topicStore(s radio.Session) *board.Store {
	dir := filepath.Dir(s.Board)
	if !filepath.IsAbs(dir) || filepath.Base(dir) != ".pitboard" || !board.ReSession.MatchString(s.BoardID) || filepath.Base(s.Board) != s.BoardID {
		return nil
	}
	return board.Open(filepath.Dir(dir), s.BoardID)
}

func topicStatus(s radio.Session) string {
	if s.Unavailable {
		return "応答なし"
	}
	st := topicStore(s)
	if st == nil {
		return "リンク待ち  a で端末へ"
	}
	b := page.Open(st)
	if b.NoSession || b.Report.Missing {
		return "報告待ち"
	}
	waiting, unread := b.Counts(false)
	var labels []string
	if waiting > 0 {
		labels = append(labels, fmt.Sprintf("あなた待ち %d", waiting))
	}
	if unread > 0 {
		labels = append(labels, fmt.Sprintf("未読 %d", unread))
	}
	if len(labels) == 0 {
		return "起動中"
	}
	return strings.Join(labels, "  ")
}

// Update pending links without admitting new rows or moving the selection.
// Socket queries may time out. Never hold up the key reader or drawing.
func (a *app) pollLinks() {
	l := a.topics
	if l.pending != nil {
		select {
		case sessions := <-l.pending:
			l.pending = nil
			for i, row := range l.rows {
				if s := sessions[row.session.ID]; row.session.Board == "" && s.Board != "" {
					l.rows[i] = topicRow{s, topicStatus(s)}
					if i == l.cur && a.msg == linkWaitHint {
						a.msg = ""
					}
				}
			}
		default:
			return
		}
	}
	if time.Now().Before(l.nextCheck) {
		return
	}
	l.nextCheck = time.Now().Add(2 * time.Second)
	waiting := false
	for i, row := range l.rows {
		if row.session.Unavailable {
			continue
		}
		if row.session.Board == "" {
			waiting = true
		} else if row.status == "報告待ち" {
			l.rows[i].status = topicStatus(row.session)
		}
	}
	if waiting {
		result := make(chan map[string]radio.Session, 1)
		l.pending = result
		go func() {
			sessions, _ := radio.Sessions()
			byID := make(map[string]radio.Session, len(sessions))
			for _, s := range sessions {
				byID[s.ID] = s
			}
			result <- byID
		}()
	}
}

func (a *app) listTopics() {
	var selected string
	if l := a.topics; l != nil && len(l.rows) > 0 {
		selected = l.rows[l.cur].session.ID
	}
	sessions, err := radio.Sessions()
	if err != nil {
		a.msg = err.Error()
		return
	}
	l := &topicList{}
	for i, s := range sessions {
		if s.ID == selected {
			l.cur = i
		}
		l.rows = append(l.rows, topicRow{s, topicStatus(s)})
	}
	a.topics = l
	a.dropBefore = time.Now()
}

func (a *app) drawTopics() {
	l := a.topics
	lines := []string{sty(bold+cStructure, "  トピック")}
	n := max(1, a.t.h-3)
	start := max(0, l.cur-n+1)
	if len(l.rows) == 0 {
		lines = append(lines, "  起動中のトピックはありません")
	}
	for i := start; i < min(len(l.rows), start+n); i++ {
		row := l.rows[i]
		s := row.session
		label := s.Name
		if label == "" {
			label = s.Agent
		}
		line := fmt.Sprintf("%s  %s  %s  %s", s.ID, label, row.status, s.Dir)
		line = truncPlain(strings.ReplaceAll(clean(line), "\n", " "), max(1, a.t.w-2))
		if i == l.cur {
			line = sty(bold+cStructure, "> "+line)
		} else {
			line = "  " + line
		}
		lines = append(lines, line)
	}
	if a.msg != "" {
		lines = append(lines, clean(a.msg))
	}
	lines = append(lines, "  enter 報告  a 端末  r 更新  esc 戻る")
	a.t.draw(lines, nil)
}

func (a *app) handleTopics(k key) {
	l := a.topics
	switch {
	case k.name == "esc" || k.r == 'q' || k.r == 'T':
		a.topics = nil
	case k.r == 'r':
		a.listTopics()
	case len(l.rows) == 0:
	case k.r == 'k' || k.name == "up":
		l.cur = max(0, l.cur-1)
	case k.r == 'j' || k.name == "down":
		l.cur = min(len(l.rows)-1, l.cur+1)
	case k.name == "enter":
		a.visit(l.rows[l.cur].session)
	case k.r == 'a':
		a.attach(l.rows[l.cur].session)
	}
}

func (a *app) saveBoard() {
	if a.saved == nil {
		a.saved = make(map[string]app)
	}
	if a.st != nil {
		state := *a
		state.topics, state.previous, state.saved = nil, nil, nil
		a.saved[a.st.Dir] = state
	}
}

const linkWaitHint = "リンク待ちです。a で端末の確認画面を開けます"

func (a *app) visit(s radio.Session) {
	if s.Board == "" && !s.Unavailable {
		a.msg = linkWaitHint
		return
	}
	st := topicStore(s)
	if st == nil || !isDir(st.Dir) {
		a.msg = "報告が見つかりません。r で更新"
		return
	}
	a.saveBoard()
	for p := a; p != nil; p = p.previous {
		if p.st != nil && p.st.Dir == st.Dir {
			*a = *p
			a.topics = nil
			a.refreshBoard()
			return
		}
	}
	// Keep the previous cursor, folds, drafts, search and undo history together.
	previous := *a
	previous.topics = nil
	next, ok := a.saved[st.Dir]
	if !ok {
		next = app{t: a.t, base: st.Base, lopen: map[int]bool{}}
		next.setStore(st)
	}
	next.kbd, next.previous, next.saved = a.kbd, &previous, a.saved
	next.refreshBoard()
	next.msg = "ctrl+t 端末  q 元の報告へ"
	*a = next
}

func (a *app) refreshBoard() {
	a.tickReload()
	a.b.Poll()
	a.keepCursor()
	a.dropBefore = time.Now()
}

func (a *app) attachCurrent() {
	if a.st == nil {
		return
	}
	dir, err := filepath.EvalSymlinks(a.st.Dir)
	if err != nil {
		a.msg = err.Error()
		return
	}
	list, err := radio.Sessions()
	if err != nil {
		a.msg = err.Error()
		return
	}
	for _, s := range list {
		if s.Board == dir {
			a.attach(s)
			return
		}
	}
	a.msg = "この報告につながる端末がありません"
}

func (a *app) attach(s radio.Session) {
	if s.Unavailable {
		a.msg = "応答がありません。r で更新"
		return
	}
	exe, err := os.Executable()
	if err != nil {
		a.msg = err.Error()
		return
	}
	err = a.t.run(exec.Command(exe, "attach", s.ID))
	a.refreshBoard()
	if err != nil {
		a.msg = "接続できませんでした。ほかの接続や終了を確認してください"
	}
}
