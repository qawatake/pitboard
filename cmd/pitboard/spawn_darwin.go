package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"unicode"

	"github.com/qawatake/pitboard/internal/radio"
)

func runSession(args []string, out io.Writer) error {
	op, args := args[0], args[1:]
	switch op {
	case "_radio":
		return radio.Worker(args)
	case "capture":
		if len(args) != 2 || args[0] != "--before-resize" {
			return errors.New("usage: pitboard capture --before-resize ID")
		}
		s, err := radio.Resolve(args[1])
		if err != nil {
			return err
		}
		text, err := s.BeforeResize()
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, text)
		return err
	case "spawn":
		fs := flag.NewFlagSet("spawn", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		dir := fs.String("C", "", "working directory")
		name := fs.String("name", "", "session name")
		if err := fs.Parse(args); err != nil {
			return err
		}
		if fs.NArg() == 0 {
			return errors.New("usage: pitboard spawn [-C DIR] [--name NAME] -- COMMAND [ARGS...]")
		}
		if strings.IndexFunc(*name, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) >= 0 {
			return errors.New("session name cannot contain whitespace or controls")
		}
		s, err := radio.Spawn(*dir, *name, fs.Args())
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, s.ID)
		return err
	case "ps":
		if len(args) > 0 {
			return errors.New("usage: pitboard ps")
		}
		list, err := radio.Sessions()
		if err != nil {
			return err
		}
		w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "ID\tNAME\tAGENT\tBOARD\tATTACHED\tDIR")
		for _, s := range list {
			if s.Unavailable {
				fmt.Fprintln(w, s.ID+"\tunavailable")
				continue
			}
			board := "-"
			if s.Board != "" {
				board = filepath.Base(s.Board)
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%t\t%s\n", s.ID, s.Name, plainField(s.Agent), plainField(board), s.Attached, plainField(s.Dir))
		}
		return w.Flush()
	}
	if len(args) != 1 {
		return fmt.Errorf("usage: pitboard %s ID", op)
	}
	s, err := radio.Resolve(args[0])
	if err != nil {
		return err
	}
	if op == "kill" {
		return s.Kill()
	}
	return s.Attach(out)
}

func plainField(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
}
