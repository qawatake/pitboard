package page

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Without a radio, a send is recorded. A 'wait' waiting for it delivers it
// ("送りました"); with none waiting, the person is asked to tell the AI and
// told how the next send can reach it by itself.
func TestSendWithoutRadio(t *testing.T) {
	b := open(t, src)
	impl := find(b.Page(false).Things, "impl")
	if _, err := b.Comment(impl.Target, "実装する", "まだ？"); err != nil {
		t.Fatal(err)
	}
	msg, err := b.Send(nil)
	if err != nil || msg != "送りました。ただ AI が待っていないので、チャットで一言伝えてください。\n"+noWaiterHint {
		t.Errorf("no waiter: %q %v", msg, err)
	}
	for _, w := range []string{"pitboard radio -- COMMAND", "pitboard wait"} {
		if !strings.Contains(noWaiterHint, w) {
			t.Errorf("the hint lacks %q", w)
		}
	}

	// This test's process stands for a waiting 'wait'.
	if err := os.WriteFile(filepath.Join(b.Store.Dir, "waiting"), []byte(strconv.Itoa(os.Getpid())+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Comment(impl.Target, "実装する", "もう一つ"); err != nil {
		t.Fatal(err)
	}
	if msg, err := b.Send(nil); err != nil || msg != "送りました" {
		t.Errorf("waiter: %q %v", msg, err)
	}
	if lines, _ := b.Store.Changes(); len(lines) != 2 {
		t.Errorf("not left for the waiter: %q", lines)
	}
}
