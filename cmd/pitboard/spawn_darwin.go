package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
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
		fs := flag.NewFlagSet(op, flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		previous := fs.Bool("before-resize", false, "screen before last shrink")
		asJSON := fs.Bool("json", false, "machine-readable output")
		if err := fs.Parse(args); err != nil {
			return err
		}
		if fs.NArg() != 1 {
			return errors.New("usage: pitboard capture [--json] [--before-resize] ID")
		}
		s, err := radio.Resolve(fs.Arg(0))
		if err != nil {
			return err
		}
		text, err := s.Capture(*previous)
		if err != nil {
			return err
		}
		if *asJSON {
			return json.NewEncoder(out).Encode(map[string]string{"id": s.ID, "text": text})
		}
		_, err = fmt.Fprintln(out, text)
		return err
	case "spawn":
		fs := flag.NewFlagSet("spawn", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		dir := fs.String("C", "", "working directory")
		name := fs.String("name", "", "session name")
		asJSON := fs.Bool("json", false, "machine-readable output")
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
		if *asJSON {
			return json.NewEncoder(out).Encode(s)
		}
		_, err = fmt.Fprintln(out, s.ID)
		if fi, statErr := os.Stdout.Stat(); err == nil && statErr == nil && fi.Mode()&os.ModeCharDevice != 0 {
			fmt.Fprintf(os.Stderr, "pitboard で一覧を開く  ›  %s を選んで Enter で報告、a で端末\n", s.ID)
		}
		return err
	case "ps", "ls":
		asJSON := len(args) == 1 && args[0] == "--json"
		if len(args) > 0 && !asJSON {
			return fmt.Errorf("usage: pitboard %s [--json]", op)
		}
		list, err := radio.Sessions()
		if err != nil {
			return err
		}
		if asJSON {
			return json.NewEncoder(out).Encode(list)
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
				board = s.BoardID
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
