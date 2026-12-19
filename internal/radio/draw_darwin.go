package radio

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"sync/atomic"
)

// The radio sends self-contained snapshots, including radios started before
// this client. The only absolute cursor position in a snapshot is its end:
// cvt.Render emits styled rows separated by CRLF, with no cursor motion.
const (
	frameStart = "\x1b[?25l\x1b[0m\x1b[H\x1b[2J"
	showCursor = "\x1b[?25h"
)

var frameEnd = regexp.MustCompile("\x1b\\[0m\x1b\\[[0-9]+;[0-9]+H")

func splitSnapshot(data []byte, eof bool) (int, []byte, error) {
	// The optional cursor show can arrive in a separate socket read.
	if bytes.HasPrefix(data, []byte(showCursor)) {
		return len(showCursor), data[:len(showCursor)], nil
	}
	if end := frameEnd.FindIndex(data); end != nil {
		n := end[1]
		if bytes.HasPrefix(data[n:], []byte(showCursor)) {
			n += len(showCursor)
		}
		return n, data[:n], nil
	}
	if eof && len(data) > 0 {
		return 0, nil, io.ErrUnexpectedEOF
	}
	return 0, nil, nil
}

// Paint only changed rows, and let Ghostty present each update atomically.
// A resize invalidates the previous layout even if only the width changed.
func drawAttached(out io.Writer, r io.Reader, footer *atomic.Pointer[string]) error {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), 64<<20)
	scanner.Split(splitSnapshot)
	var previous []string
	var previousFooter *string
	var last string
	for scanner.Scan() {
		raw := scanner.Text()
		if raw == showCursor {
			if _, err := io.WriteString(out, raw); err != nil {
				return err
			}
			last = ""
			continue
		}
		hint := footer.Load()
		if hint == previousFooter && raw == last {
			continue
		}
		mode, body, ok := strings.Cut(raw, frameStart)
		pos := strings.LastIndex(body, "\x1b[0m\x1b[")
		if !ok || pos < 0 {
			return errors.New("invalid radio snapshot")
		}
		rows := strings.Split(body[:pos], "\r\n")
		var b strings.Builder
		b.WriteString("\x1b[?2026h")
		b.WriteString(mode)
		if hint != previousFooter || len(rows) != len(previous) {
			b.WriteString(frameStart)
			b.WriteString(*hint)
			previous = nil
		} else {
			b.WriteString("\x1b[?25l")
		}
		for y, line := range rows {
			if previous != nil && previous[y] == line {
				continue
			}
			fmt.Fprintf(&b, "\x1b[%d;1H\x1b[2K%s", y+1, line)
		}
		b.WriteString(body[pos:])
		b.WriteString("\x1b[?2026l")
		if _, err := io.WriteString(out, b.String()); err != nil {
			return err
		}
		previous, previousFooter, last = rows, hint, raw
	}
	return scanner.Err()
}
