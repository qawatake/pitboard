package viewer

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"runtime"
	"time"

	"github.com/qawatake/pitboard/internal/board"
)

// clipTimeout is how long getting the clipboard's image may take.
const clipTimeout = 3 * time.Second

// clipboardImage gets the image on the clipboard as PNG (tests replace
// it). board.ErrNoImage when there is none, or no way to get it.
var clipboardImage = func(ctx context.Context) ([]byte, error) {
	switch runtime.GOOS {
	case "darwin":
		return macClipboard(ctx, "")
	default:
		for _, c := range [][]string{
			{"wl-paste", "--type", "image/png"},
			{"xclip", "-selection", "clipboard", "-t", "image/png", "-o"},
		} {
			if _, err := exec.LookPath(c[0]); err != nil {
				continue
			}
			if b, err := limitedOutput(ctx, exec.CommandContext(ctx, c[0], c[1:]...)); err == nil && bytes.HasPrefix(b, []byte(pngMagic)) {
				return b, nil
			} else if errors.Is(err, board.ErrTooLarge) {
				return nil, err
			}
		}
		return nil, board.ErrNoImage
	}
}

// macClipboard gets the image on the pasteboard named name ("" for the
// general one, which is the clipboard) as PNG, through JXA: osascript asks
// NSPasteboard for the PNG data itself and writes it to stdout. This is
// fast (about 0.07 s), unlike AppleScript's `the clipboard as «class
// PNGf»`, which packs the data into an Apple event (about 1.5 s for a
// 600 KB screenshot). Other images (TIFF, JPEG, a copied image file) are
// turned into PNG through NSImage.
func macClipboard(ctx context.Context, name string) ([]byte, error) {
	args := []string{"-l", "JavaScript", "-e", macClipScript}
	if name != "" {
		args = append(args, name)
	}
	b, err := limitedOutput(ctx, exec.CommandContext(ctx, "osascript", args...))
	switch {
	case errors.Is(err, board.ErrTooLarge):
		return nil, err
	case err != nil || !bytes.HasPrefix(b, []byte(pngMagic)):
		return nil, board.ErrNoImage
	}
	return b, nil
}

// pngMagic starts every PNG file.
const pngMagic = "\x89PNG\r\n\x1a\n"

// macClipScript writes the pasteboard's image as PNG to stdout, or nothing.
const macClipScript = `ObjC.import('AppKit');
function run(argv) {
  const pb = argv.length > 0 ? $.NSPasteboard.pasteboardWithName(argv[0]) : $.NSPasteboard.generalPasteboard;
  let d = pb.dataForType($.NSPasteboardTypePNG);
  if (d.isNil()) {
    const img = $.NSImage.alloc.initWithPasteboard(pb);
    if (img.isNil()) return;
    const rep = $.NSBitmapImageRep.imageRepWithData(img.TIFFRepresentation);
    if (rep.isNil()) return;
    d = rep.representationUsingTypeProperties($.NSBitmapImageFileTypePNG, $({}));
    if (d.isNil()) return;
  }
  $.NSFileHandle.fileHandleWithStandardOutput.writeData(d);
}`

// limitedOutput runs c and returns its output, up to board.ImageMax.
func limitedOutput(ctx context.Context, c *exec.Cmd) ([]byte, error) {
	var out bytes.Buffer
	c.Stdout = &limitWriter{w: &out, n: board.ImageMax + 1}
	c.Stderr = io.Discard
	c.WaitDelay = 500 * time.Millisecond
	err := c.Run()
	if out.Len() > board.ImageMax {
		return nil, board.ErrTooLarge
	}
	return out.Bytes(), err
}

type limitWriter struct {
	w io.Writer
	n int
}

func (l *limitWriter) Write(p []byte) (int, error) {
	if l.n <= 0 {
		return len(p), nil // dropped: already too large
	}
	k := min(len(p), l.n)
	l.n -= k
	if _, err := l.w.Write(p[:k]); err != nil {
		return 0, err
	}
	return len(p), nil
}

// pasteImage is ctrl+v in the editor: the clipboard's image goes in as
// [Image #N] at the cursor.
func (a *app) pasteImage() {
	if !a.canWrite() {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), clipTimeout)
	defer cancel()
	data, err := clipboardImage(ctx)
	if err == nil && len(data) == 0 {
		err = board.ErrNoImage
	}
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			err = fmt.Errorf("クリップボードの画像を %v で取り出せませんでした", clipTimeout)
		}
		a.msg = err.Error()
		return
	}
	n, err := a.st.SaveImage(data, ".png")
	if err != nil {
		a.msg = err.Error()
		return
	}
	a.in.ed.Insert([]rune(fmt.Sprintf("[Image #%d]", n))...)
}

// pastedImage is called when a paste ends in the editor: if what was pasted
// (from the rune index start to the cursor) is the path of one image file,
// it is copied and replaced by [Image #N].
func (a *app) pastedImage(start int) {
	e := &a.in.ed
	if start < 0 || start > e.pos || !a.canWrite() {
		return
	}
	p := board.ImageFileOf(string(e.text[start:e.pos]))
	if p == "" {
		return
	}
	n, err := a.st.CopyImage(p)
	if err != nil {
		a.msg = err.Error()
		return
	}
	e.cut(start, e.pos)
	e.Insert([]rune(fmt.Sprintf("[Image #%d]", n))...)
}

// withImages is s drawn in style base, with "[Image #N]" faint.
func withImages(s, base string) text {
	var t text
	for {
		m := board.ReImageRef.FindStringIndex(s)
		if m == nil {
			return append(t, plainText(s, base)...)
		}
		t = append(t, plainText(s[:m[0]], base)...)
		t = append(t, plainText(s[m[0]:m[1]], base+dim)...)
		s = s[m[1]:]
	}
}
