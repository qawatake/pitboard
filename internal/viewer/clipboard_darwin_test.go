package viewer

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/qawatake/pitboard/internal/board"
)

// putPasteboard puts the file at path on the pasteboard named name as the
// type typ ("" leaves the pasteboard empty; "text" puts a string).
func putPasteboard(t *testing.T, name, typ, path string) {
	t.Helper()
	script := `ObjC.import('AppKit');
function run(argv) {
  const pb = $.NSPasteboard.pasteboardWithName(argv[0]);
  pb.clearContents;
  if (argv[1] === 'text') pb.setStringForType('hello', $.NSPasteboardTypeString);
  else if (argv[1] !== '') pb.setDataForType($.NSData.dataWithContentsOfFile(argv[2]), argv[1]);
}`
	if out, err := exec.Command("osascript", "-l", "JavaScript", "-e", script, name, typ, path).CombinedOutput(); err != nil {
		t.Fatalf("put %s: %v %s", typ, err, out)
	}
}

// The real osascript, on a private pasteboard (the person's clipboard is
// left alone).
func TestMacClipboard(t *testing.T) {
	if _, err := exec.LookPath("osascript"); err != nil {
		t.Skip("no osascript")
	}
	name := fmt.Sprintf("pitboard-test-%d", os.Getpid())
	t.Cleanup(func() {
		exec.Command("osascript", "-l", "JavaScript", "-e",
			`ObjC.import('AppKit'); function run(a) { $.NSPasteboard.pasteboardWithName(a[0]).releaseGlobally }`, name).Run()
	})
	dir := t.TempDir()

	img := image.NewRGBA(image.Rect(0, 0, 4, 3))
	img.Set(1, 1, color.RGBA{255, 0, 0, 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	pngPath := filepath.Join(dir, "a.png")
	if err := os.WriteFile(pngPath, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	tiffPath := filepath.Join(dir, "a.tiff")
	if err := exec.Command("sips", "-s", "format", "tiff", pngPath, "--out", tiffPath).Run(); err != nil {
		t.Fatal(err)
	}
	bigPath := filepath.Join(dir, "big.png")
	if err := os.WriteFile(bigPath, append([]byte(pngMagic), make([]byte, board.ImageMax)...), 0o644); err != nil {
		t.Fatal(err)
	}
	notPNG := filepath.Join(dir, "not.png")
	if err := os.WriteFile(notPNG, []byte("<html>"), 0o644); err != nil {
		t.Fatal(err)
	}

	get := func() ([]byte, error) {
		ctx, cancel := context.WithTimeout(context.Background(), clipTimeout)
		defer cancel()
		return macClipboard(ctx, name)
	}

	// PNG: the same bytes.
	putPasteboard(t, name, "public.png", pngPath)
	start := time.Now()
	b, err := get()
	if err != nil || !bytes.Equal(b, buf.Bytes()) {
		t.Errorf("png: %d bytes, %v", len(b), err)
	}
	t.Logf("png took %v", time.Since(start))

	// TIFF only: turned into a PNG of the same image.
	putPasteboard(t, name, "public.tiff", tiffPath)
	b, err = get()
	if err != nil {
		t.Fatalf("tiff: %v", err)
	}
	got, err := png.Decode(bytes.NewReader(b))
	if err != nil || got.Bounds() != img.Bounds() {
		t.Fatalf("tiff: not the png: %v", err)
	}
	if r, _, _, _ := got.At(1, 1).RGBA(); r>>8 != 255 {
		t.Errorf("tiff: pixel %v", got.At(1, 1))
	}

	// No image.
	for _, typ := range []string{"", "text"} {
		putPasteboard(t, name, typ, "")
		if b, err := get(); !errors.Is(err, board.ErrNoImage) {
			t.Errorf("%q: %d bytes, %v", typ, len(b), err)
		}
	}

	// Not a PNG, though the pasteboard says it is.
	putPasteboard(t, name, "public.png", notPNG)
	if b, err := get(); !errors.Is(err, board.ErrNoImage) {
		t.Errorf("not png: %d bytes, %v", len(b), err)
	}

	// Too large.
	putPasteboard(t, name, "public.png", bigPath)
	if b, err := get(); !errors.Is(err, board.ErrTooLarge) {
		t.Errorf("big: %d bytes, %v", len(b), err)
	}
}
