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

// Keep the order of surviving rows while new topics arrive. The selection
// follows a radio ID, never the occupant of a screen position.
type topicList struct {
	rows      []topicRow
	cur       int
	pending   <-chan topicUpdate
	nextCheck time.Time
	err       error
}

type topicUpdate struct {
	rows []topicRow
	err  error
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
	if b.AwaitingRequest() {
		return "依頼できます"
	}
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

func (a *app) listTopics() {
	a.topics = &topicList{}
	a.topics.refresh()
}

// A blocked socket or a slow filesystem must not stall navigation. Only the
// current list receives its results, even if it was closed and opened again.
func (l *topicList) refresh() {
	if l.pending != nil {
		return
	}
	l.nextCheck = time.Now().Add(time.Second)
	result := make(chan topicUpdate, 1)
	l.pending = result
	go func() {
		var update topicUpdate
		update.err = page.Safely(func() error {
			sessions, err := radio.Sessions()
			if err != nil {
				return err
			}
			for _, s := range sessions {
				update.rows = append(update.rows, topicRow{s, topicStatus(s)})
			}
			return nil
		})
		result <- update
	}()
}

func (l *topicList) updates() <-chan topicUpdate {
	if l == nil {
		return nil
	}
	return l.pending
}

func (a *app) updateTopics(update topicUpdate) {
	l := a.topics
	l.pending = nil
	l.err = update.err
	if l.err != nil {
		return
	}

	byID := make(map[string]topicRow, len(update.rows))
	for _, row := range update.rows {
		byID[row.session.ID] = row
	}
	rows := make([]topicRow, 0, len(update.rows))
	cur := -1
	for i, old := range l.rows {
		row, ok := byID[old.session.ID]
		if !ok {
			continue
		}
		if i == l.cur {
			cur = len(rows)
		}
		rows = append(rows, row)
		delete(byID, old.session.ID)
	}
	for _, row := range update.rows {
		if _, newTopic := byID[row.session.ID]; newTopic {
			rows = append(rows, row)
		}
	}
	if len(l.rows) == 0 && l.cur == 0 {
		cur = 0
	}
	if a.msg == linkWaitHint && (cur < 0 || cur >= len(rows) || rows[cur].session.Board != "") {
		a.msg = ""
	}
	l.rows, l.cur = rows, cur
}

func (a *app) drawTopics() {
	l := a.topics
	lines := []string{sty(bold+cStructure, "  トピック")}
	n := max(1, a.t.h-3)
	start := max(0, l.cur-n+1)
	if len(l.rows) == 0 && l.err == nil {
		if l.pending != nil && l.rows == nil {
			lines = append(lines, "  読み込み中…")
		} else {
			lines = append(lines, "  起動中のトピックはありません")
		}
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
	} else if l.err != nil {
		lines = append(lines, clean(l.err.Error()))
	} else if l.cur < 0 && len(l.rows) > 0 {
		lines = append(lines, "  j / k でトピックを選択")
	}
	lines = append(lines, "  enter 報告  a 端末  esc 戻る")
	a.t.draw(lines, nil)
}

func (a *app) handleTopics(k key) {
	l := a.topics
	switch {
	case k.name == "esc" || k.r == 'q' || k.r == 'T':
		a.topics = nil
	case k.r == 'r':
		l.refresh()
	case len(l.rows) == 0:
	case k.r == 'k' || k.name == "up":
		l.cur = max(0, l.cur-1)
	case k.r == 'j' || k.name == "down":
		l.cur = min(len(l.rows)-1, l.cur+1)
	case l.cur < 0:
		// The selected radio ended. Require a deliberate choice before acting.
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
		a.msg = "報告が見つかりません"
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
		a.msg = "応答がありません"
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
