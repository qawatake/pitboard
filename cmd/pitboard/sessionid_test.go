package main

import (
	"os"
	"strings"
	"testing"

	"github.com/qawatake/pitboard/internal/board"
)

// $PITBOARD_SESSION (or -s) holding the whole id finds a board named by its
// head, and makes a new board under the whole id when there is none.
func TestWholeIDFindsBoardByHead(t *testing.T) {
	const id = "0a1b2c3d-4e5f-6789-abcd-ef0123456789"
	base := t.TempDir()
	t.Chdir(base)
	t.Setenv("PITBOARD_SESSION", id)
	var out strings.Builder
	if err := run([]string{"path"}, &out); err != nil {
		t.Fatal(err)
	}
	if want := board.Open(base, id).ReportPath(); strings.TrimSpace(out.String()) != want {
		t.Errorf("new board at %q, want %q", out.String(), want)
	}

	base = t.TempDir()
	t.Chdir(base)
	head := board.Open(base, "0a1b2c3d")
	os.MkdirAll(head.Dir, 0o755)
	out.Reset()
	if err := run([]string{"path"}, &out); err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(out.String()) != head.ReportPath() {
		t.Errorf("found %q, want the head's board %q", out.String(), head.ReportPath())
	}
}
