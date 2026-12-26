package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"

	"github.com/qawatake/pitboard/internal/board"
	"github.com/qawatake/pitboard/internal/page"
	"github.com/qawatake/pitboard/internal/report"
)

// The row commands: read a part of the board, or change one row, without
// reading or writing all of report.md.

const (
	usageSet = "usage: pitboard set ID|SECTION [TEXT] [NAME=VALUE ...] [--clear] [--add LINE ...] [--in SECTION [--top] | --before ID | --after ID] [-q]"
	usageNew = "usage: pitboard new ID TITLE [NAME=VALUE ...] [--add LINE ...] (--in SECTION [--top] | --before ID | --after ID) [-q]"
	usageAsk = "usage: pitboard ask ID QUESTION a=OPTION b=OPTION ... (--in SECTION [--top] | --before ID | --after ID)"
	usageRm  = "usage: pitboard rm ID..."
)

// attrNames are the attributes set takes as NAME=VALUE; any other word
// with "=" is text.
var reAttrArg = regexp.MustCompile(`^(state|status|note|wait|look|quiet|title|path|url|at)=`)

var reOptionArg = regexp.MustCompile(`^([a-z])=`)

type editArgs struct {
	words []string // the arguments that are text
	edit  report.Edit
	opts  []report.Attr
}

// readEditArgs reads the arguments after a row command's ID. options:
// "a=TEXT" is an Ask's Option (ask).
func readEditArgs(args []string, options bool) (editArgs, error) {
	var a editArgs
	value := func(i int, name string) (string, error) {
		if i+1 >= len(args) {
			return "", fmt.Errorf("%s needs a value", name)
		}
		return args[i+1], nil
	}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		name, v, hasV := strings.Cut(arg, "=")
		if !strings.HasPrefix(arg, "-") || len(arg) == 1 {
			switch {
			case options && reOptionArg.MatchString(arg):
				a.opts = append(a.opts, report.Attr{Name: arg[:1], Value: arg[2:]})
			case !options && reAttrArg.MatchString(arg):
				if name == "title" {
					a.edit.Title, a.edit.HasTitle = v, true
				} else {
					a.edit.Attrs = append(a.edit.Attrs, report.Attr{Name: name, Value: v})
				}
			default:
				a.words = append(a.words, arg)
			}
			continue
		}
		flag := strings.TrimLeft(name, "-")
		get := func() (string, error) {
			if hasV {
				return v, nil
			}
			s, err := value(i, "--"+flag)
			i++
			return s, err
		}
		var err error
		switch flag {
		case "q", "quiet":
			if flag == "quiet" && hasV {
				return a, fmt.Errorf("not written: --quiet is -q and takes no value; for the attribute of a Section or Fold write quiet=%s", v)
			}
			a.edit.Quiet = true
		case "top":
			a.edit.Place.Top = true
		case "clear":
			a.edit.Clear = true
		case "add", "a":
			var s string
			s, err = get()
			a.edit.Add = append(a.edit.Add, s)
		case "in":
			a.edit.Place.In, err = get()
		case "before":
			a.edit.Place.Before, err = get()
		case "after":
			a.edit.Place.After, err = get()
		case "title":
			a.edit.Title, err = get()
			a.edit.HasTitle = true
		default:
			return a, fmt.Errorf("unknown flag %s", arg)
		}
		if err != nil {
			return a, err
		}
	}
	return a, nil
}

// runRow is show, set, new, ask and rm.
func runRow(st *board.Store, cmd string, args []string, out io.Writer) error {
	if cmd != "show" {
		// Two edits at once would each write over the other's.
		unlock, err := lockReport(st)
		if err != nil {
			return err
		}
		defer unlock()
	}
	path := st.ReportPath()
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("no report yet: write %s first", path)
		}
		return err
	}
	src := string(b)
	var next string
	switch cmd {
	case "show":
		switch len(args) {
		case 0:
			return showOutline(st, out)
		case 1:
			s, err := report.RowSource(src, args[0])
			if err != nil {
				return err
			}
			fmt.Fprintln(out, s)
			return nil
		}
		return errors.New("usage: pitboard show [ID | SECTION]")
	case "set":
		if len(args) < 2 {
			return errors.New(usageSet)
		}
		a, err := readEditArgs(args[1:], false)
		if err != nil {
			return fmt.Errorf("set: %w", err)
		}
		switch len(a.words) {
		case 0:
		case 1:
			if a.edit.HasTitle {
				return errors.New("set: two titles (TEXT and title=)")
			}
			a.edit.Title, a.edit.HasTitle = a.words[0], true
		default:
			return fmt.Errorf("set: one TEXT (the new title) at most; quote it: %q", strings.Join(a.words, " "))
		}
		a.edit.Unread = unreadMarks(st)
		if next, err = report.SetRow(src, args[0], a.edit); err != nil {
			return err
		}
	case "new":
		if len(args) < 2 {
			return errors.New(usageNew)
		}
		a, err := readEditArgs(args[1:], false)
		if err != nil {
			return fmt.Errorf("new: %w", err)
		}
		title := strings.Join(a.words, " ")
		if a.edit.HasTitle {
			title = a.edit.Title
		}
		if title == "" {
			return errors.New(usageNew)
		}
		if next, err = report.NewItem(src, args[0], title, a.edit); err != nil {
			return err
		}
	case "ask":
		if len(args) < 2 {
			return errors.New(usageAsk)
		}
		a, err := readEditArgs(args[1:], true)
		if err != nil {
			return fmt.Errorf("ask: %w", err)
		}
		if len(a.words) != 1 {
			return fmt.Errorf("ask: give the question as one quoted argument (%s)", usageAsk)
		}
		if next, err = report.NewAsk(src, args[0], a.words[0], a.opts, a.edit.Place); err != nil {
			return err
		}
	case "rm":
		if len(args) == 0 {
			return errors.New(usageRm)
		}
		if next, err = report.RemoveRows(src, args); err != nil {
			return err
		}
	}
	if err := writeReport(path, next); err != nil {
		return err
	}
	noteWritten(st, cmd, args, next)
	st.NoteProblems(out)
	return nil
}

// noteWritten records the row the AI wrote (or the rows it removed), for
// settle to tie to the thoughts it answers (see board.AIRecord), -q or
// not (-q only leaves the row unmarked). A Section (set by its title) is
// not a row. The record is a help, not the edit: failing to write it
// fails nothing.
func noteWritten(st *board.Store, cmd string, args []string, src string) {
	if cmd == "rm" {
		_ = st.NoteRowsRemoved(args)
		return
	}
	if len(args) == 0 {
		return
	}
	nodes, _, err := report.Parse(src)
	if err != nil || report.ByID(nodes, args[0]) == nil {
		return
	}
	_ = st.NoteRowWritten(args[0])
}

// lockReport holds the lock the row commands take while they read and
// write report.md.
func lockReport(st *board.Store) (func(), error) {
	f, err := os.OpenFile(filepath.Join(st.Dir, ".report.lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		return nil, err
	}
	return func() {
		syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		f.Close()
	}, nil
}

// writeReport replaces the report at once, so a viewer never reads half.
func writeReport(path, s string) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".report-*.md")
	if err != nil {
		return err
	}
	if _, err := f.WriteString(s); err != nil {
		f.Close()
		os.Remove(f.Name())
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(f.Name())
		return err
	}
	return os.Rename(f.Name(), path)
}

// showOutline prints the board one row a line: the title, each Section,
// and the rows in it with their id, state and the start of their title.
// "●" is a mark the person has not read, "?" an Ask awaiting an answer.
func showOutline(st *board.Store, out io.Writer) error {
	b := page.Open(st)
	r := b.Report
	switch {
	case r.Missing:
		return fmt.Errorf("missing report: %s", r.Path)
	case r.Err != "":
		return errors.New(r.Err)
	case r.ReadErr != "":
		return errors.New(r.ReadErr)
	}
	src, err := os.ReadFile(r.Path)
	if err != nil {
		return err
	}
	nodes, probs, err := report.Parse(string(src))
	if err != nil {
		return err
	}
	marks := map[string]string{}
	if len(probs) == 0 {
		for _, l := range b.Lines(true) {
			id := l.Node.ID
			if w := l.Node.Wrap; w != nil && w.Row != nil {
				id = w.Row.ID
			}
			switch l.Mark {
			case page.MarkNew:
				if marks[id] == "" {
					marks[id] = "●"
				}
			case page.MarkWaiting:
				marks[id] = "?"
			}
		}
	}
	var walk func(ns []*report.Node, depth int)
	walk = func(ns []*report.Node, depth int) {
		pad := strings.Repeat("  ", depth)
		text := 0
		flush := func() {
			if text > 0 {
				fmt.Fprintf(out, "%s(%d lines)\n", pad, text)
				text = 0
			}
		}
		for _, n := range ns {
			switch n.Kind {
			case report.KindPara, report.KindPlain, report.KindCode:
				text++
				continue
			}
			flush()
			mark := marks[n.ID]
			title := board.CutTitle(strings.Join(strings.Fields(n.Title()), " "), 40)
			switch n.Kind {
			case report.KindTitle:
				fmt.Fprintf(out, "# %s\n", n.Text)
			case report.KindSection:
				fmt.Fprintf(out, "## %s\n", n.Text)
				walk(n.Kids, 0)
			case report.KindDetails:
				id := ""
				if n.ID != "" {
					id = " " + n.ID
				}
				fmt.Fprintf(out, "%s%s[Fold%s] %s\n", pad, mark, id, n.Text)
				walk(n.Kids, depth+1)
			case report.KindQuestion:
				fmt.Fprintf(out, "%s%s%s ask: %s\n", pad, mark, n.ID, title)
			case report.KindDoor:
				fmt.Fprintf(out, "%s%s%s door: %s\n", pad, mark, n.ID, title)
			case report.KindNotice:
				fmt.Fprintf(out, "%s%s%s notice: %s\n", pad, mark, n.ID, title)
			case report.KindTodo, report.KindDoing, report.KindDone:
				var tags []string
				switch n.Kind {
				case report.KindDoing:
					tags = append(tags, "doing")
				case report.KindDone:
					tags = append(tags, "done")
				}
				if n.Status != "" {
					tags = append(tags, n.Status)
				}
				if n.Wait != "" {
					tags = append(tags, "wait=you")
				}
				t := ""
				if len(tags) > 0 {
					t = " [" + strings.Join(tags, " ") + "]"
				}
				fmt.Fprintf(out, "%s%s%s%s %s\n", pad, mark, n.ID, t, title)
			}
		}
		flush()
	}
	walk(nodes, 0)
	if len(probs) > 0 {
		fmt.Fprintf(out, "(report.md has %d problem(s): pitboard check)\n", len(probs))
	}
	return nil
}
