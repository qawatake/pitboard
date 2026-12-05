package main

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/qawatake/pitboard/internal/board"
	"github.com/qawatake/pitboard/internal/page"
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
		n := line.Node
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
		if _, err := fmt.Fprintln(out, label, id, title); err != nil {
			return err
		}
	}
	return nil
}
