package viewer

import (
	"os"
	"strings"
	"testing"

	"github.com/qawatake/pitboard/internal/board"
)

// A viewer opened before the AI made its board waits, and shows the board
// once it is made, whether the viewer was given the whole session id and
// the board is named by its head, the other way round, or the same name.
func TestViewerFindsBoardMadeLater(t *testing.T) {
	const id = "0a1b2c3d-4e5f-6789-abcd-ef0123456789"
	for _, c := range []struct{ given, made string }{
		{id, "0a1b2c3d"},
		{"0a1b2c3d", id},
		{id, id},
	} {
		base := t.TempDir()
		os.MkdirAll(base+"/.pitboard", 0o755)
		a := testApp(t, board.Open(base, c.given))
		if !a.b.NoSession {
			t.Fatalf("%s: a session before the board was made", c.given)
		}
		a.lookForSession()
		if !a.b.NoSession {
			t.Fatalf("%s: found a board that is not there", c.given)
		}
		st := board.Open(base, c.made)
		os.MkdirAll(st.Dir, 0o755)
		os.WriteFile(st.ReportPath(), []byte("<Title>made by the AI</Title>\n"), 0o644)
		a.lookForSession()
		if a.b.NoSession || a.st.Session != c.made {
			t.Errorf("given %s, made %s: viewer on %q (no session: %v)", c.given, c.made, a.st.Session, a.b.NoSession)
			continue
		}
		a.draw()
		if s := shown(a); !strings.Contains(s, "made by the AI") {
			t.Errorf("given %s, made %s: not shown:\n%s", c.given, c.made, s)
		}
	}
}

// Another session's board, or a head too short to be one, is not taken.
func TestViewerIgnoresOtherBoards(t *testing.T) {
	const id = "0a1b2c3d-4e5f-6789-abcd-ef0123456789"
	base := t.TempDir()
	for _, n := range []string{"0a1b", "0a1b2c3e", "0a1b2c3d-4e5f-0000"} {
		os.MkdirAll(board.Open(base, n).Dir, 0o755)
	}
	a := testApp(t, board.Open(base, id))
	a.lookForSession()
	if !a.b.NoSession {
		t.Errorf("took %q", a.st.Session)
	}
}
