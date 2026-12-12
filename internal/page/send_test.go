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
	t.Run("PITBOARD_SEND command", func(t *testing.T) { sendIgnoringEnvironment(t, "command") })
	t.Run("PITBOARD_SEND=herdr", func(t *testing.T) { sendIgnoringEnvironment(t, "herdr") })
	t.Run("PITBOARD_SEND=ghostty", func(t *testing.T) { sendIgnoringEnvironment(t, "ghostty") })
	t.Run("herdr on PATH", func(t *testing.T) { sendIgnoringEnvironment(t, "") })
}

// sendIgnoringEnvironment puts a herdr, an osascript and a ps that leave
// a mark first on PATH, sets $PITBOARD_SEND (a command that leaves one,
// herdr, ghostty or nothing), then sends.
func sendIgnoringEnvironment(t *testing.T, env string) {
	dir := t.TempDir()
	sent := filepath.Join(dir, "sent")
	prompted := filepath.Join(dir, "prompted")
	if env == "command" {
		env = "touch " + sent
	}
	t.Setenv("PITBOARD_SEND", env)
	for _, name := range []string{"herdr", "osascript", "ps"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\ntouch "+prompted+"\necho '{}'\n"), 0o755); err != nil {
			t.Fatal(err)
		}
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
		t.Error("herdr, osascript or ps ran inside a test")
	}
}
