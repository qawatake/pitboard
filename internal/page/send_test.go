package page

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Tests never send through the person's $PITBOARD_SEND or their herdr: a
// test that gives no target sends nowhere, whatever the environment says.
func TestSendIgnoresEnvironmentInTests(t *testing.T) {
	t.Run("PITBOARD_SEND", func(t *testing.T) { sendIgnoringEnvironment(t, true) })
	t.Run("herdr on PATH", func(t *testing.T) { sendIgnoringEnvironment(t, false) })
}

// sendIgnoringEnvironment puts a herdr that leaves a mark first on PATH,
// and (withCommand) a $PITBOARD_SEND that leaves one, then sends.
func sendIgnoringEnvironment(t *testing.T, withCommand bool) {
	dir := t.TempDir()
	sent := filepath.Join(dir, "sent")
	prompted := filepath.Join(dir, "prompted")
	if withCommand {
		t.Setenv("PITBOARD_SEND", "touch "+sent)
	} else {
		t.Setenv("PITBOARD_SEND", "")
	}
	herdr := filepath.Join(dir, "herdr")
	if err := os.WriteFile(herdr, []byte("#!/bin/sh\ntouch "+prompted+"\necho '{}'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	b := open(t, src)
	impl := find(b.Page(false).Things, "impl")
	if _, err := b.Comment(impl.Target, "実装する", "まだ？"); err != nil {
		t.Fatal(err)
	}
	msg, err := b.Send(nil)
	if err != nil || !strings.HasPrefix(msg, "送りました。ただ AI が待っていないので") {
		t.Errorf("send: %q %v", msg, err)
	}
	time.Sleep(200 * time.Millisecond)
	if _, err := os.Stat(sent); err == nil {
		t.Error("$PITBOARD_SEND ran inside a test")
	}
	if _, err := os.Stat(prompted); err == nil {
		t.Error("herdr on PATH ran inside a test")
	}
}
