// Package web is pitboard's second screen: the board in a browser
// (pitboard serve). It is built only on internal/page, so it shows the
// same parts with the same words, marks and rules as the terminal viewer,
// and both may run at once on the same board.
//
// The server listens on 127.0.0.1 only, and its URLs carry no key: what
// keeps other sites out is guard (ServeHTTP). Every request must name this
// server as its Host (127.0.0.1:<port> or localhost:<port>), which a DNS
// rebinding does not; and every request that changes anything (any method
// but GET and HEAD) must carry this server's own Origin, which a page of
// another site cannot send. No CORS header is ever sent, so another site
// cannot read an answer either. Every response forbids anything but this
// server's own scripts, styles and images.
package web

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/qawatake/pitboard/internal/board"
	"github.com/qawatake/pitboard/internal/page"
	"github.com/qawatake/pitboard/internal/report"
)

//go:embed static
var staticFS embed.FS

// CSP is the Content-Security-Policy of every response.
const CSP = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' blob:; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

// PollInterval is how often the board is checked for changes (the
// terminal viewer's tick).
var PollInterval = 500 * time.Millisecond

// tabIdle is how long a browser tab's board (its undo history) is kept
// without a request.
const tabIdle = time.Hour

// Options is how 'pitboard serve' runs.
type Options struct {
	Port int  // 0: a free port chosen by the system; PortDefault: see Listen
	Open bool // open the URL in the default browser (unless a page of it connects within OpenWait)
	// ForceOpen opens it even when a page connects.
	ForceOpen bool
	Out       io.Writer // where the URL is printed (nil: nowhere)
	// Boards are registered at start (the foreground server's own board).
	Boards []*board.Store
	// Registry is the file the registered boards are kept in, restored at
	// start ("": not kept).
	Registry string
	// Listening is called once the server listens, with its port (for the
	// state file of a background server).
	Listening func(port int)
	// Gallery serves for the gallery's check (scripts/web-gallery.sh): a
	// page may be put in a state by ?ui= (PageJSON.Gallery), and the clock
	// is GalleryNow. Never set by a plain 'pitboard serve'.
	Gallery bool
}

// Server is the boards in a browser: one server for every board
// registered, each under /s/<id>/.
type Server struct {
	port     int
	registry string
	gallery  bool

	mu     sync.Mutex
	boards map[string]*hosted // by id
	order  []*hosted          // as registered
	// gone is the tombstones of the boards no longer shown: their ids go
	// to no other board.
	gone []Registered
	// saveMu makes the registry's writes one at a time.
	saveMu sync.Mutex
	// subs is the open event streams, each with its board's id ("" the
	// index: told of every change).
	subs map[chan struct{}]string
	done chan struct{}
}

// hosted is one board the server shows.
type hosted struct {
	id      string
	st      *board.Store
	added   time.Time
	gallery bool // the server's Options.Gallery

	mu    sync.Mutex // tabs
	tabs  map[string]*tab
	watch *page.Board // the board the watcher polls (its goroutine only)
	// missed is how many polls in a row did not find its directory (the
	// watcher's goroutine only).
	missed int
}

// tab is one browser tab's board: its own undo history (page.Board.Hist),
// and the lines as it was last shown them (by token).
type tab struct {
	mu   sync.Mutex
	b    *page.Board
	used time.Time
	seen map[string]seenLine
	// again is the press last dropped while the cursor's line settled
	// (page.Touch.Again).
	again        string
	retractAgain int // comment and placement of the last guarded x
	retractAt    float64
	// say is what to tell the person with the next page (a hidden line
	// came back), once.
	say string
}

// seenLine is a line as a tab was shown it.
type seenLine struct {
	seen   page.Seen
	target string       // what comments on it are recorded against
	title  string       // its title then (report.Node.Title)
	node   *report.Node // the line then (to tell whether it was rewritten)
}

// New makes a server for o (not yet listening): the boards of its
// registry that are still there, then o.Boards.
func New(o Options) (*Server, error) {
	s := &Server{
		port: o.Port, registry: o.Registry, gallery: o.Gallery,
		boards: map[string]*hosted{}, subs: map[chan struct{}]string{}, done: make(chan struct{}),
	}
	if o.Gallery {
		page.Clock = func() time.Time { return GalleryNow }
	}
	s.restore()
	for _, st := range o.Boards {
		if _, err := s.Register(st.Base, st.Session); err != nil {
			return nil, err
		}
	}
	return s, nil
}

// The default port is "PITB" on a phone keypad (P=7 I=4 T=8 B=2), as mo's
// 6275 is "MARK". When something else holds it, the next ones are tried.
const (
	DefaultPort  = 7482
	DefaultTries = 10 // DefaultPort .. DefaultPort+9, then any free one
	PortDefault  = -1 // Options.Port: the default (DefaultPort and on)
)

// Listen listens on 127.0.0.1: port exactly (0: a free one chosen by the
// system), or for PortDefault, the first free of DefaultPort and the
// DefaultTries-1 after it, else a free one.
func Listen(port int) (net.Listener, error) {
	if port == PortDefault {
		return listenFrom(DefaultPort, DefaultTries)
	}
	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil && port != 0 {
		return nil, fmt.Errorf("port %d: %w (leave out --port to use a free one)", port, err)
	}
	return ln, err
}

func listenFrom(first, tries int) (net.Listener, error) {
	for p := first; p < first+tries; p++ {
		if ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(p))); err == nil {
			return ln, nil
		}
	}
	return net.Listen("tcp", "127.0.0.1:0")
}

// Run serves until ctx ends: prints the URL, opens it unless told not to,
// and shuts down cleanly.
func Run(ctx context.Context, o Options) error {
	s, err := New(o)
	if err != nil {
		return err
	}
	ln, err := Listen(o.Port)
	if err != nil {
		return err
	}
	s.port = ln.Addr().(*net.TCPAddr).Port
	url := s.URL()
	if len(o.Boards) == 1 {
		url = s.BoardURL(s.idOf(o.Boards[0]))
	}
	if o.Out != nil {
		fmt.Fprintln(o.Out, url)
	}
	if o.Listening != nil {
		o.Listening(s.port)
	}
	if o.Open {
		id := ""
		if len(o.Boards) == 1 {
			id = s.idOf(o.Boards[0])
		}
		go func() {
			// A tab already open (the server started again) comes back by
			// itself: then no second one.
			if !o.ForceOpen && s.awaitWatcher(id, time.Now().Add(OpenWait)) {
				return
			}
			OpenBrowser(url)
		}()
	}
	hs := &http.Server{Handler: s, ReadHeaderTimeout: 10 * time.Second}
	go s.watchLoop()
	errc := make(chan error, 1)
	go func() { errc <- hs.Serve(ln) }()
	select {
	case <-ctx.Done():
	case err := <-errc:
		s.Close()
		return err
	}
	s.Close()
	sctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := hs.Shutdown(sctx); err != nil && !errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return nil
}

// Close ends the watcher and every open event stream.
func (s *Server) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	select {
	case <-s.done:
	default:
		close(s.done)
	}
}

// URL is the address of the index.
func (s *Server) URL() string { return fmt.Sprintf("http://127.0.0.1:%d/", s.port) }

// BoardURL is the address of board id.
func (s *Server) BoardURL(id string) string {
	return fmt.Sprintf("http://127.0.0.1:%d/s/%s/", s.port, id)
}

// SetPort is for tests that serve without Run.
func (s *Server) SetPort(p int) { s.port = p }

// OpenWait is how long after the server starts a page already open may
// take to come back before serve opens another.
const OpenWait = 3 * time.Second

// Watching says whether a page of board id ("" the index) has its event
// stream open.
func (s *Server) Watching(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, of := range s.subs {
		if of == id {
			return true
		}
	}
	return false
}

// awaitWatcher waits until a page of board id is open, or until.
func (s *Server) awaitWatcher(id string, until time.Time) bool {
	for {
		if s.Watching(id) {
			return true
		}
		if time.Now().After(until) {
			return false
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// OpenBrowser opens url in the default browser; failing is not an error
// (the URL is printed).
func OpenBrowser(url string) {
	cmd := "xdg-open"
	if runtime.GOOS == "darwin" {
		cmd = "open"
	}
	c := exec.Command(cmd, url)
	c.Stdout, c.Stderr = nil, nil
	if err := c.Start(); err == nil {
		go c.Wait() // failure is not an error: the URL is printed
	}
}

// ServeHTTP checks every request, then routes it: the index and the
// shared files at the top, each board under /s/<id>/, and the command
// line's calls (register, forget) under /api/.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Security-Policy", CSP)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cache-Control", "no-store")
	if msg := s.guard(r); msg != "" {
		http.Error(w, msg, http.StatusForbidden)
		return
	}
	p := r.URL.Path
	if rest, ok := strings.CutPrefix(p, "/s/"); ok {
		id, sub, _ := strings.Cut(rest, "/")
		b := s.board(id)
		if b == nil {
			// Never registered, or gone since (forgotten, or its directory
			// went): its page says this on its banner, and tries again.
			http.Error(w, MsgGone, http.StatusNotFound)
			return
		}
		if !strings.Contains(rest, "/") {
			http.Redirect(w, r, "/s/"+id+"/", http.StatusSeeOther)
			return
		}
		s.serveBoard(w, r, b, "/"+sub)
		return
	}
	switch {
	case strings.HasPrefix(p, MdJSPath) && (r.Method == http.MethodGet || r.Method == http.MethodHead):
		handleMdJS(w, r, p[len(MdJSPath):])
	case p == "/api/boards" && r.Method == http.MethodGet:
		s.handleBoards(w, r)
	case p == "/api/events" && r.Method == http.MethodGet:
		s.handleEvents(w, r, "")
	case p == "/api/register" && r.Method == http.MethodPost:
		s.post(w, r, s.handleRegister)
	case p == "/api/forget" && r.Method == http.MethodPost:
		s.post(w, r, s.handleForget)
	case p == "/api/watching" && r.Method == http.MethodGet:
		writeJSON(w, Watching{Watching: s.Watching(r.URL.Query().Get("id"))})
	case (r.Method == http.MethodGet || r.Method == http.MethodHead) && !strings.HasPrefix(p, "/api/"):
		switch p {
		case "/":
			p = "/home.html"
		case "/_gallery":
			p = "/gallery.html" // every part and layer in each of its states
		case "/favicon.ico":
			// What a browser asks for when the page names no icon (an
			// HTML file of a board's files/): pitboard's own.
			p = "/favicon.svg"
		}
		s.handleStatic(w, r, p)
	default:
		http.Error(w, "pitboard: この操作は受けません", http.StatusMethodNotAllowed)
	}
}

// serveBoard routes a request under /s/<id>/ (p is the rest, from /).
func (s *Server) serveBoard(w http.ResponseWriter, r *http.Request, b *hosted, p string) {
	switch {
	case p == "/" && (r.Method == http.MethodGet || r.Method == http.MethodHead):
		s.handleStatic(w, r, "/index.html")
	case p == "/api/page" && r.Method == http.MethodGet:
		b.handlePage(w, r)
	case p == "/api/events" && r.Method == http.MethodGet:
		s.handleEvents(w, r, b.id)
	case p == fileEventsPath && r.Method == http.MethodGet:
		s.handleFileEvents(w, r, b)
	case p == "/api/act" && r.Method == http.MethodPost:
		s.post(w, r, b.handleAct)
	case p == "/api/send" && r.Method == http.MethodPost:
		s.post(w, r, b.handleSend)
	case p == "/api/image" && r.Method == http.MethodPost:
		s.post(w, r, b.handleImage)
	case strings.HasPrefix(p, "/api/image/") && r.Method == http.MethodGet:
		b.handleImageGet(w, r, p[len("/api/image/"):])
	case strings.HasPrefix(p, "/"+FilesDir+"/") && (r.Method == http.MethodGet || r.Method == http.MethodHead):
		b.handleFile(w, r, p[len("/"+FilesDir+"/"):])
	case !strings.HasPrefix(p, "/api/") && (r.Method == http.MethodGet || r.Method == http.MethodHead):
		http.NotFound(w, r)
	default:
		http.Error(w, "pitboard: この操作は受けません", http.StatusMethodNotAllowed)
	}
}

// Refusals of guard.
const (
	MsgBadHost   = "pitboard: このアドレスでは開けません。pitboard serve が出した URL (http://127.0.0.1:<port>/…) を使ってください"
	MsgBadOrigin = "pitboard: ほかのページからの操作は受けません"
)

// guard is the one check of every request, before it is routed: "" lets
// it through, else it is refused with what it says. The Host must be this
// server's (a DNS rebinding names another). A request that may change
// anything (every method but GET and HEAD: a comment, an answer, a key, an
// image, a board registered or forgotten) must also carry this server's
// own Origin; one without an Origin is refused too. The command line sends
// it as well (no page of another site can). GET and HEAD change nothing
// on the board; the one thing a GET keeps (the rows a page was shown, in
// handlePage) is kept only for a request with TabHeader, which another
// site cannot send without asking first (CORS), and is never let to.
func (s *Server) guard(r *http.Request) string {
	if !s.hostOK(r.Host) {
		return MsgBadHost
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead && !s.originOK(r.Header.Get("Origin")) {
		return MsgBadOrigin
	}
	return ""
}

func (s *Server) hostOK(host string) bool {
	p := strconv.Itoa(s.port)
	return host == "127.0.0.1:"+p || host == "localhost:"+p
}

func (s *Server) originOK(origin string) bool {
	p := strconv.Itoa(s.port)
	return origin == "http://127.0.0.1:"+p || origin == "http://localhost:"+p
}

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request, name string) {
	sub, _ := fs.Sub(staticFS, "static")
	b, err := fs.ReadFile(sub, name[1:])
	if err != nil {
		http.NotFound(w, r)
		return
	}
	ct := "text/plain; charset=utf-8"
	switch {
	case strings.HasSuffix(name, ".html"):
		ct = "text/html; charset=utf-8"
	case strings.HasSuffix(name, ".js"):
		ct = "text/javascript; charset=utf-8"
	case strings.HasSuffix(name, ".css"):
		ct = "text/css; charset=utf-8"
	case strings.HasSuffix(name, ".svg"):
		ct = "image/svg+xml"
	case strings.HasSuffix(name, ".json"):
		ct = "application/json; charset=utf-8"
	}
	w.Header().Set("Content-Type", ct)
	w.Write(b)
}

// tabOf is the board of the browser tab id. Idle tabs are dropped.
func (b *hosted) tabOf(id string) *tab {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := time.Now()
	for k, t := range b.tabs {
		if now.Sub(t.used) > tabIdle {
			delete(b.tabs, k)
		}
	}
	if len(id) == 0 || len(id) > 64 {
		id = "-"
	}
	t := b.tabs[id]
	if t == nil {
		t = &tab{b: page.Open(b.st), seen: map[string]seenLine{}}
		b.tabs[id] = t
	}
	t.used = now
	return t
}

// fresh reads again what changed on disk; a session that did not exist
// when the tab opened is opened once it does.
func (t *tab) fresh() {
	if t.b.NoSession {
		if _, err := os.Stat(t.b.Store.Dir); err == nil {
			t.b = page.Open(t.b.Store)
			return
		}
	}
	if t.b.Report.Path != "" && t.b.Report.Stale() {
		// As the terminal: a hidden line the AI rewrote comes back, and
		// the person is told (the record as it was, the report as it is).
		hidden := t.b.HiddenKeys()
		t.b.Report.Load()
		if msg := t.b.Reappeared(hidden); msg != "" {
			t.say = msg
		}
	}
	t.b.Changed()
}

func statDir(p string) (bool, error) {
	fi, err := os.Stat(p)
	if err != nil {
		return false, err
	}
	return fi.IsDir(), nil
}
