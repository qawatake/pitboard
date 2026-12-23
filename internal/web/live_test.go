package web

import (
	"bufio"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// dest asks as a browser does for d (Sec-Fetch-Dest).
func dest(d string) func(*http.Request) {
	return func(r *http.Request) { r.Header.Set("Sec-Fetch-Dest", d) }
}

// A tab opened on a file gets the shell, the shell's frame the file with
// live-frame.js, and anyone else the file as it is.
func TestLiveAnswers(t *testing.T) {
	f := setup(t)
	f.put("n.md", "# T & <b>\n\ntext")
	f.put("h.html", `<!doctype html><title>A &amp; "B"</title><link rel="icon" href='p.png"x'><p>hi`)
	f.put("v.svg", `<svg xmlns="http://www.w3.org/2000/svg"><title>Vec</title><g/></svg>`)
	f.put("p.png", string(pngBytes(t)))
	f.put("a.txt", "text")
	f.put("d.pdf", "%PDF")
	f.put("x.bin", "bytes")
	for _, c := range []struct{ name, title string }{
		{"n.md", "<title>T &amp; b</title>"}, {"h.html", "<title>A &amp; &#34;B&#34;</title>"}, {"v.svg", "<title>Vec</title>"}, {"p.png", "<title>p.png</title>"},
	} {
		resp, body := f.getFile(f.base+"/files/"+c.name, dest("document"))
		csp := resp.Header.Get("Content-Security-Policy")
		if resp.StatusCode != 200 || !strings.Contains(body, MdJSPath+"live.js") || !strings.Contains(body, c.title) {
			t.Errorf("%s: no shell: %d\n%s", c.name, resp.StatusCode, body)
		}
		at := "http://" + f.host
		for _, want := range []string{
			"default-src 'none'", "script-src " + at + "/_md/live.js;", "frame-ancestors 'none'", "form-action 'none'", "base-uri 'none'",
			"frame-src " + at + f.base + "/files/;", "connect-src " + at + f.base + "/files/ " + at + f.base + "/api/file-events;",
		} {
			if !strings.Contains(csp, want) {
				t.Errorf("%s: the shell's CSP lacks %q: %s", c.name, want, csp)
			}
		}
		if strings.Contains(csp, "unsafe") {
			t.Errorf("%s: %s", c.name, csp)
		}
		// Nor any other request.
		for _, d := range []string{"", "image", "empty", "script"} {
			resp, raw := f.getFile(f.base+"/files/"+c.name, dest(d))
			if strings.Contains(raw, "live") || !strings.Contains(resp.Header.Get("Content-Security-Policy"), "frame-ancestors 'none'") {
				t.Errorf("%s for %q is not as it is: %.200s", c.name, d, raw)
			}
			if resp.Header.Get("Vary") != "Sec-Fetch-Dest" || resp.Header.Get("Cache-Control") != "no-store" {
				t.Errorf("%s: may be cached: %v", c.name, resp.Header)
			}
		}
	}
	if _, body := f.getFile(f.base+"/files/h.html", dest("document")); !strings.Contains(body, `<link rel="icon" href="p.png&#34;x">`) {
		t.Errorf("icon:\n%s", body)
	}
	for _, name := range []string{"n.md", "h.html", "v.svg"} {
		resp, body := f.getFile(f.base+"/files/"+name, dest("iframe"))
		csp := resp.Header.Get("Content-Security-Policy")
		if !strings.Contains(body, MdJSPath+"live-frame.js") {
			t.Errorf("%s: no script in the frame:\n%s", name, body)
		}
		if !strings.HasPrefix(csp, "sandbox allow-scripts allow-top-navigation-by-user-activation; default-src 'none';") || !strings.Contains(csp, "frame-ancestors 'self'") || strings.Contains(csp, "allow-same-origin") {
			t.Errorf("%s: the frame's CSP: %s", name, csp)
		}
		if strings.Contains(csp, "connect-src") && !strings.Contains(csp, "connect-src 'none'") {
			t.Errorf("%s: the frame may connect: %s", name, csp)
		}
	}
	// These have no live tab.
	for _, name := range []string{"a.txt", "d.pdf", "x.bin"} {
		if _, body := f.getFile(f.base+"/files/"+name, dest("document")); strings.Contains(body, "live.js") {
			t.Errorf("%s has a shell", name)
		}
	}
	if resp, _ := f.getFile(f.base+"/files/none.md", dest("document")); resp.StatusCode != 404 {
		t.Errorf("a shell for no file: %d", resp.StatusCode)
	}
}

var reKey = regexp.MustCompile(`data-key="([0-9a-f]{32})"`)

// The shell and its framed file have the same key, which another file, or
// the same name on another board, does not; the file as it is has none.
func TestLiveKey(t *testing.T) {
	f := setup(t)
	files := []string{"a.html", "b.html", "n.md", "v.svg"}
	f.put("a.html", "a")
	f.put("b.html", "a")
	f.put("n.md", "a")
	f.put("v.svg", "<svg></svg>")
	seen := map[string]string{}
	for _, name := range files {
		_, shell := f.getFile(f.base+"/files/"+name, dest("document"))
		_, framed := f.getFile(f.base+"/files/"+name, dest("iframe"))
		_, raw := f.getFile(f.base+"/files/"+name, nil)
		s, in := reKey.FindStringSubmatch(shell), reKey.FindStringSubmatch(framed)
		if s == nil || in == nil || s[1] != in[1] {
			t.Fatalf("%s: keys %v and %v", name, s, in)
		}
		if strings.Contains(raw, "data-key") {
			t.Errorf("%s: a key in the file as it is", name)
		}
		if other := seen[s[1]]; other != "" {
			t.Errorf("%s and %s have one key", name, other)
		}
		seen[s[1]] = name
	}
	if fileKey("one", "a.html") == fileKey("two", "a.html") {
		t.Error("two boards' files have one key")
	}
	if st := f.watchFile("a.html")(5 * time.Second); st == nil || seen[st.Key] != "a.html" {
		t.Errorf("the stream's key: %+v", st)
	}
}

// A Markdown file too large to render says so in the shell's frame too.
func TestLiveTooLarge(t *testing.T) {
	f := setup(t)
	f.put("n.md", strings.Repeat("x", fileMax+1))
	for d, ancestors := range map[string]string{"iframe": "'self'", "empty": "'none'"} {
		resp, _ := f.getFile(f.base+"/files/n.md", dest(d))
		csp := resp.Header.Get("Content-Security-Policy")
		if resp.StatusCode != 413 || !strings.HasPrefix(csp, "sandbox") || !strings.Contains(csp, "frame-ancestors "+ancestors) {
			t.Errorf("%s: %d %s", d, resp.StatusCode, csp)
		}
	}
}

// watchFile opens the event stream of name; next waits for its next event.
func (f *fixture) watchFile(name string) (next func(time.Duration) *fileState) {
	f.t.Helper()
	resp := f.req("GET", "/api/file-events?name="+name, nil, func(r *http.Request) {
		r.Header.Set("Sec-Fetch-Site", "same-origin")
	})
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		f.t.Fatalf("%s: %d", name, resp.StatusCode)
	}
	c := make(chan fileState, 10)
	go func() {
		for sc := bufio.NewScanner(resp.Body); sc.Scan(); {
			if d, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
				var st fileState
				json.Unmarshal([]byte(d), &st)
				c <- st
			}
		}
	}()
	return func(d time.Duration) *fileState {
		select {
		case st := <-c:
			return &st
		case <-time.After(d):
			return nil
		}
	}
}

// The stream says what the file is now, then each change of it: written,
// replaced by rename, deleted (nothing) and made again; for a page also a
// change of any file beside it, for a picture only its own.
func TestFileEvents(t *testing.T) {
	old := FilePollInterval
	FilePollInterval = 20 * time.Millisecond
	t.Cleanup(func() { FilePollInterval = old })
	f := setup(t)
	files := filepath.Join(f.st.Dir, FilesDir)
	f.put("n.md", "# One")
	f.put("p.png", string(pngBytes(t)))
	f.put("sub/deep/a.css", "a")
	const soon, quiet = 5 * time.Second, 250 * time.Millisecond
	page, pic := f.watchFile("n.md"), f.watchFile("p.png")
	first := page(soon)
	if first == nil || first.Title != "One" || pic(soon) == nil {
		t.Fatalf("not told what is now: %+v", first)
	}
	if _, body := f.getFile(f.base+"/files/n.md", dest("document")); !strings.Contains(body, `data-v="`+first.V+`"`) {
		t.Errorf("the shell and the stream differ (%s):\n%s", first.V, body)
	}
	v := first.V
	changed := func(what string) *fileState {
		t.Helper()
		st := page(soon)
		if st == nil || st.V == v {
			t.Fatalf("%s: not told: %+v", what, st)
		}
		v = st.V
		if more := page(quiet); more != nil {
			t.Errorf("%s: told twice", what)
		}
		return st
	}
	f.put("n.md", "# Two")
	if st := changed("written"); st.Title != "Two" {
		t.Errorf("title %q", st.Title)
	}
	f.put(".n.md.tmp", "# Three!!") // a name never served is not looked at
	if st := page(quiet); st != nil {
		t.Errorf("told of a dot file: %+v", st)
	}
	if err := os.Rename(filepath.Join(files, ".n.md.tmp"), filepath.Join(files, "n.md")); err != nil {
		t.Fatal(err)
	}
	changed("renamed over")
	f.put("sub/deep/a.css", "abc")
	changed("a file in a folder")
	if st := pic(quiet); st != nil {
		t.Errorf("the picture is told of other files: %+v", st)
	}
	if err := os.Remove(filepath.Join(files, "n.md")); err != nil {
		t.Fatal(err)
	}
	if st := page(quiet); st != nil {
		t.Errorf("told of a file gone: %+v", st)
	}
	f.put("n.md", "# Again and longer")
	changed("made again")
	f.put("p.png", string(pngBytes(t))+"x")
	if pic(soon) == nil {
		t.Error("the picture's own change is not told")
	}
	if f.s.Watching(f.s.idOf(f.st)) {
		t.Error("a file's tab counts as a tab of the board")
	}
}

// Only a page of this server may have the stream: not a file in its
// sandbox (Origin null), nor another site; and only of a file under files/.
func TestFileEventsRefused(t *testing.T) {
	f := setup(t)
	f.put("n.md", "x")
	f.put("a.txt", "x")
	const at = "/api/file-events?name="
	for _, h := range [][2]string{
		{"Origin", "null"}, {"Origin", "http://evil.example"}, {"Origin", "http://127.0.0.1:1"},
		{"Sec-Fetch-Site", "cross-site"}, {"Sec-Fetch-Site", "same-site"},
	} {
		resp := f.req("GET", at+"n.md", nil, func(r *http.Request) { r.Header.Set(h[0], h[1]) })
		if resp.StatusCode != 403 {
			t.Errorf("%s: %s: %d", h[0], h[1], resp.StatusCode)
		}
	}
	for _, name := range []string{"", "../report.md", "..%2freport.md", ".x.md", "a.txt", "sub%5cx.md"} {
		if resp := f.req("GET", at+name, nil, nil); resp.StatusCode != 404 {
			t.Errorf("%q: %d", name, resp.StatusCode)
		}
	}
}

// Looking for changes stays inside files/ and is bounded.
func TestFileVersionBounds(t *testing.T) {
	f := setup(t)
	f.put("n.md", "x")
	files := filepath.Join(f.st.Dir, FilesDir)
	out := t.TempDir()
	secret := filepath.Join(out, "s.md")
	os.WriteFile(secret, []byte("a"), 0o644)
	os.Symlink(secret, filepath.Join(files, "out.md"))
	os.Symlink(out, filepath.Join(files, "outdir"))
	os.Symlink(".", filepath.Join(files, "loop"))
	root, err := os.OpenRoot(files)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	v := fileVersion(root, "n.md")
	os.WriteFile(secret, []byte("longer"), 0o644)
	if v == "" || fileVersion(root, "n.md") != v {
		t.Error("looks outside files/")
	}
	if fileVersion(root, "out.md") != "" {
		t.Error("a link out has a version")
	}
	for i := range fileWatchMax + 500 {
		if err := os.WriteFile(filepath.Join(files, "f"+strings.Repeat("0", i%7)+string(rune('a'+i%26))+time.Duration(i).String()), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	start := time.Now()
	if v = fileVersion(root, "n.md"); v == "" {
		t.Error("no version in a large folder")
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("a look took %v", d)
	}
	f.put("n.md", "changed")
	if fileVersion(root, "n.md") == v {
		t.Error("the file's own change is not seen in a large folder")
	}
}
