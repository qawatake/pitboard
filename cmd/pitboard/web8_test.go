package main

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/qawatake/pitboard/internal/web"
)

// plainGet asks the server at port for path with nothing but the request
// (a tab that outlived a restart, a bookmark).
func plainGet(t *testing.T, port int, path string) int {
	t.Helper()
	resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d%s", port, path))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

// A board's URL is the same across a restart (on the same port), and it
// and its calls work with no key: a bookmark, or a tab left open.
func TestServeURLKept(t *testing.T) {
	_, sd := serveBoard(t)
	url := serveCmd(t, "--no-open")
	s, _ := runningServe(sd)
	serveCmd(t, "--stop")
	again := serveCmd(t, "--no-open", "--port", strconv.Itoa(s.Port))
	if again != url || again != fmt.Sprintf("http://127.0.0.1:%d/s/srv1/", s.Port) {
		t.Errorf("after restart %q, want %q", again, url)
	}
	if c := plainGet(t, s.Port, "/s/srv1/api/page"); c != 200 {
		t.Errorf("page after restart: %d", c)
	}
	// A change from the command line's way (its Origin) goes through; one
	// without an Origin does not.
	req, _ := http.NewRequest("POST", fmt.Sprintf("http://127.0.0.1:%d/s/srv1/api/act", s.Port), strings.NewReader(`{"action":"undo"}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("POST without Origin: %d", resp.StatusCode)
	}
	s2, _ := runningServe(sd)
	var r web.Result
	if err := call(s2, http.MethodPost, "/s/srv1/api/act", web.Act{Action: "undo"}, &r); err != nil {
		t.Errorf("POST with its Origin: %v", err)
	}
}

// serve opens the browser unless a tab of the board is (or comes back
// within web.OpenWait of a restart); --open always, --no-open never.
func TestServeOpensOnce(t *testing.T) {
	_, sd := serveBoard(t)
	var mu sync.Mutex
	var opened []string
	openBrowser = func(u string) { mu.Lock(); opened = append(opened, u); mu.Unlock() }
	t.Cleanup(func() { openBrowser = web.OpenBrowser })
	n := func() int { mu.Lock(); defer mu.Unlock(); return len(opened) }
	serveCmd(t)
	if n() != 1 {
		t.Fatalf("first serve opened %d", n())
	}
	s, _ := runningServe(sd)
	// A tab: its event stream.
	req, _ := http.NewRequest("GET", fmt.Sprintf("http://127.0.0.1:%d/s/srv1/api/events", s.Port), nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	serveCmd(t)
	if n() != 1 {
		t.Errorf("opened again with a tab open: %d", n())
	}
	serveCmd(t, "--open")
	if n() != 2 {
		t.Errorf("--open did not open: %d", n())
	}
	resp.Body.Close()
	// Restarted, the tab comes back within the wait: no second tab.
	serveCmd(t, "--stop")
	go func() {
		for range 40 {
			time.Sleep(100 * time.Millisecond)
			if s2, ok := runningServe(sd); ok {
				req, _ := http.NewRequest("GET", fmt.Sprintf("http://127.0.0.1:%d/s/srv1/api/events", s2.Port), nil)
				if r, err := http.DefaultClient.Do(req); err == nil {
					t.Cleanup(func() { r.Body.Close() })
					return
				}
			}
		}
	}()
	serveCmd(t, "--port", strconv.Itoa(s.Port))
	if n() != 2 {
		t.Errorf("restart with the tab coming back opened another: %d", n())
	}
	serveCmd(t, "--no-open")
	if n() != 2 {
		t.Errorf("--no-open opened")
	}
}
