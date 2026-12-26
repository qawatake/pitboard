package main

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/qawatake/pitboard/internal/board"
	"github.com/qawatake/pitboard/internal/page"
	"github.com/qawatake/pitboard/internal/report"
)

func listUnread(st *board.Store, out io.Writer) error {
	b := page.Open(st)
	r := b.Report
	switch {
	case r.Missing:
		return fmt.Errorf("missing report: %s", r.Path)
	case r.Err != "":
		return errors.New(r.Err)
	case r.ReadErr != "":
		return errors.New(r.ReadErr)
	case len(r.Probs) > 0:
		return fmt.Errorf("report.md has %d problem(s). Run: pitboard -s %s check", len(r.Probs), board.ShortSession(st))
	}

	for _, line := range b.Lines(false) {
		var label string
		switch line.Mark {
		case page.MarkNew:
			label = "unread"
		case page.MarkWaiting:
			label = "awaiting"
		default:
			continue
		}
		if _, err := fmt.Fprintln(out, label, whichLine(line.Node)); err != nil {
			return err
		}
	}
	return nil
}

// whichLine is the id and title of a marked line; for a line of a <Look>,
// the id of the row it is in and the lines of report.md it is on.
func whichLine(n *report.Node) string {
	id := n.ID
	title := strings.Join(strings.Fields(n.Title()), " ")
	if l := n.Wrap; l != nil {
		if l.Row != nil {
			id = l.Row.ID
		}
		title = fmt.Sprintf("L%d-L%d %s", l.StartLine, l.EndLine, page.TextHead(title))
	}
	if id == "" {
		id = "-"
	}
	return id + " " + title
}

// unreadMarks is report.Edit.Unread for the board of st: what 'pitboard
// unread' lists as unread, worded as it does.
func unreadMarks(st *board.Store) func([]*report.Node) map[*report.Node]string {
	return func(nodes []*report.Node) map[*report.Node]string {
		out := map[*report.Node]string{}
		for _, l := range page.Open(st).UnreadLines(nodes) {
			out[l.Node] = "unread " + whichLine(l.Node)
		}
		return out
	}
}
