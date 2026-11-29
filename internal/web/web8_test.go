package web

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/qawatake/pitboard/internal/board"
)

// The URLs carry no key: a server started again (the same boards) serves
// the same URL, and an open tab's calls, with nothing to log in with.
func TestURLWithoutKey(t *testing.T) {
	f := setup(t)
	if u := f.s.BoardURL("abc"); u != "http://127.0.0.1:"+strconv.Itoa(portOfURL(f.ts.URL))+"/s/abc/" {
		t.Errorf("BoardURL %s", u)
	}
	if strings.Contains(f.s.URL(), "?") {
		t.Errorf("URL %s", f.s.URL())
	}
	again, _ := New(Options{Boards: f.s.boardsOf()})
	again.SetPort(portOfURL(f.ts.URL))
	f.s = again
	f.ts.Config.Handler = again
	if resp := f.req("GET", f.base+"/", nil, nil); resp.StatusCode != 200 || resp.Header.Get("Set-Cookie") != "" {
		t.Errorf("page after a restart: %d %q", resp.StatusCode, resp.Header.Get("Set-Cookie"))
	}
	if resp := f.req("POST", "/api/act", Act{Action: "undo"}, nil); resp.StatusCode != 200 {
		t.Errorf("act after a restart: %d", resp.StatusCode)
	}
}

// /api/watching says whether a page of a board has its stream open (the
// command line's call).
func TestWatching(t *testing.T) {
	f := setup(t)
	id := strings.TrimPrefix(f.base, "/s/")
	boardless["/api/watching?id="+id] = true
	watching := func() bool {
		resp := f.req("GET", "/api/watching?id="+id, nil, nil)
		var w Watching
		if err := json.NewDecoder(resp.Body).Decode(&w); err != nil {
			t.Fatalf("watching: %d %v", resp.StatusCode, err)
		}
		return w.Watching
	}
	if watching() {
		t.Error("watching with no page")
	}
	ev := f.req("GET", "/api/events", nil, nil)
	defer ev.Body.Close()
	if !f.s.awaitWatcher(id, time.Now().Add(2*time.Second)) || !watching() {
		t.Error("not watching with the stream open")
	}
	if f.s.Watching("") {
		t.Error("the index watched")
	}
}

func (s *Server) boardsOf() []*board.Store {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*board.Store
	for _, h := range s.order {
		out = append(out, h.st)
	}
	return out
}

func portOfURL(u string) int {
	_, p, _ := strings.Cut(strings.TrimPrefix(u, "http://"), ":")
	n, _ := strconv.Atoi(p)
	return n
}
