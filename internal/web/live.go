package web

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// An open tab of a board's file shows the file anew when it changes. The
// file itself must stay sandboxed with no network, so it cannot listen for
// that: a tab opened on a file (a top-level navigation, which a browser
// marks Sec-Fetch-Dest: document) gets a small page of the server's own,
// the shell, which holds the file in a sandboxed frame of the same URL
// (Sec-Fetch-Dest: iframe) and listens to handleFileEvents. A picture needs
// no frame: the shell shows it as an <img>. Any other request (curl, an
// <img src>, a browser that sends no Sec-Fetch-Dest) gets the file as it
// is. The scripts are mdjs/live.js (the shell) and mdjs/live-frame.js,
// added to a framed file to tell its scroll position and folds, to put them
// back, and to make its links act on the tab.

// FilePollInterval is how often the files of an open tab are looked at.
// A change is told once two looks agree (a file is not shown half written).
var FilePollInterval = 250 * time.Millisecond

const (
	// fileUnsettled is how many looks in a row may differ before the
	// change is told anyway (a file written without a pause).
	fileUnsettled = 4
	// fileWatchMax is how many files and folders under files/ are looked
	// at for one that may use the others; those past it are not watched.
	fileWatchMax = 2000
	// fileHead is how much of an HTML file is read for its title and icon.
	fileHead = 256 << 10
)

// frameSandbox is what a file may do in the shell's frame: run scripts,
// and take the tab elsewhere only when the person clicks.
const frameSandbox = "allow-scripts allow-top-navigation-by-user-activation"

// frameCSP is csp (FileCSP, MarkdownScriptCSP) for the shell's frame. Only
// a page of this server may hold it, and of those only the shell can
// (everything else's CSP has no frame-src).
func frameCSP(csp string) string {
	return strings.Replace(strings.Replace(csp, "sandbox allow-scripts;", "sandbox "+frameSandbox+";", 1),
		"frame-ancestors 'none'", "frame-ancestors 'self'", 1)
}

// How the shell shows a file.
const (
	liveFrame   = "frame"
	livePicture = "picture"
)

// liveKind is how the shell shows a file of extension ext; "" is a file
// served as it is to every request (text, PDF, video, a download).
func liveKind(ext string) string {
	switch ext {
	case ".md", ".markdown", ".html", ".htm", ".svg":
		return liveFrame
	case ".png", ".jpg", ".jpeg", ".gif", ".webp":
		return livePicture
	}
	return ""
}

// fileKey is what tells the shell of the file name of board id that a page
// in its frame is that file: given to the shell and to the framed file
// only. Another file, which the frame may go to, has another key and
// cannot make this one.
func fileKey(id, name string) string {
	m := hmac.New(sha256.New, []byte(liveSecret))
	fmt.Fprintf(m, "%s\x00%s", id, name)
	return hex.EncodeToString(m.Sum(nil)[:16])
}

var liveSecret = rand.Text()

func frameScript(key string) string {
	return `<script src="` + MdJSPath + `live-frame.js" data-key="` + key + `"></script>`
}

// addFrameScript is an HTML or SVG file with live-frame.js: after an HTML
// page's end, where it changes nothing before it; as the last element of
// an SVG. One it cannot be put in goes as it is.
func addFrameScript(ext, key string, b []byte) []byte {
	if bytes.HasPrefix(b, []byte("\xff\xfe")) || bytes.HasPrefix(b, []byte("\xfe\xff")) {
		return b // UTF-16
	}
	if ext != ".svg" {
		return append(b, frameScript(key)...)
	}
	end := bytes.LastIndex(b, []byte("</svg>"))
	if end < 0 {
		return b
	}
	return slices.Concat(b[:end],
		[]byte(`<script xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" xlink:href="`+MdJSPath+`live-frame.js" data-key="`+key+`"/>`),
		b[end:])
}

// liveCSS is the shell's style. Its colors follow the system's as the
// frame's do, so that what shows before the file is painted is no flash;
// a Markdown file's shell has that page's background.
const liveCSS = `
:root{color-scheme:light dark}
html,body{margin:0;height:100%}
.frame{overflow:hidden}
.md,.md iframe{background:#fff}
iframe{position:absolute;top:0;left:0;width:100%;height:100%;border:0;background:Canvas}
.picture body{display:flex;min-width:100%;min-height:100%;width:max-content;height:max-content}
.picture{background:#0e0e0e}
img{display:block;margin:auto;max-width:100vw;max-height:100vh;background:#e6e6e6}
img.small{cursor:zoom-in}
img.full{max-width:none;max-height:none;cursor:zoom-out}
@media (prefers-color-scheme:dark){.md,.md iframe{background:#0d1117}}
@media print{.frame{overflow:visible}.picture{background:none}}
`

var liveCSSHash = func() string {
	h := sha256.Sum256([]byte(liveCSS))
	return "'sha256-" + base64.StdEncoding.EncodeToString(h[:]) + "'"
}()

// shellCSP is the shell's Content-Security-Policy: its own script, and
// this board's files and their events, on host (the request's, checked by
// guard). Its frame can go nowhere but to those files.
func shellCSP(host, base string) string {
	at := "http://" + host
	return "default-src 'none'; script-src " + at + MdJSPath + "live.js; style-src " + liveCSSHash +
		"; img-src 'self' data:; connect-src " + at + base + "/" + FilesDir + "/ " + at + base + fileEventsPath +
		"; frame-src " + at + base + "/" + FilesDir + "/; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"
}

// fileEventsPath is the event stream of a file (?name=), under the board.
const fileEventsPath = "/api/file-events"

// fileState is what the shell is told of a file: V changes when the file
// (or one it may use) does; Title and Icon are the tab's; Key is fileKey.
type fileState struct {
	V     string `json:"v"`
	Title string `json:"title"`
	Icon  string `json:"icon"`
	Key   string `json:"key"`
}

// handleShell answers a tab opened on the file name with the shell.
func (h *hosted) handleShell(w http.ResponseWriter, r *http.Request, root *os.Root, name string) {
	ext := strings.ToLower(path.Ext(name))
	st := fileState{V: fileVersion(root, name)}
	st.Title, st.Icon = fileTitle(root, name)
	base := "/s/" + h.id
	class := liveKind(ext)
	if ext == ".md" || ext == ".markdown" {
		class += " md"
	}
	icon := ""
	if st.Icon != "" {
		icon = `<link rel="icon" href="` + html.EscapeString(st.Icon) + `">` + "\n"
	}
	w.Header().Set("Content-Security-Policy", shellCSP(r.Host, base))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprintf(w, `<!DOCTYPE html>
<html class="%s" data-v="%s" data-key="%s" data-events="%s"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
%s<title>%s</title>
<style>%s</style></head>
<body><script src="%slive.js"></script></body></html>
`, class, st.V, fileKey(h.id, name), html.EscapeString(base+fileEventsPath+"?name="+url.QueryEscape(name)), icon, html.EscapeString(st.Title), liveCSS, MdJSPath)
}

var (
	reTitle    = regexp.MustCompile(`(?is)<title(?:\s[^>]*)?>(.*?)</title`)
	reSVGTitle = regexp.MustCompile(`(?is)<svg[^>]*>\s*<title(?:\s[^>]*)?>(.*?)</title`)
	reLink     = regexp.MustCompile(`(?is)<link\s[^>]*>`)
	reIconRel  = regexp.MustCompile(`(?is)\srel\s*=\s*(?:"[^"]*\bicon\b[^"]*"|'[^']*\bicon\b[^']*'|icon\b)`)
	reHref     = regexp.MustCompile(`(?is)\shref\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'>]+))`)
)

// fileTitle is the title and the icon the file name gives its tab, as far
// as its source says them ("" none).
func fileTitle(root *os.Root, name string) (title, icon string) {
	ext := strings.ToLower(path.Ext(name))
	if liveKind(ext) == livePicture {
		return path.Base(name), ""
	}
	f, err := openRegular(root, name)
	if err != nil {
		return "", ""
	}
	defer f.Close()
	md := ext == ".md" || ext == ".markdown"
	limit := int64(fileHead)
	if md {
		limit = fileMax
	}
	b, _ := io.ReadAll(io.LimitReader(f, limit))
	src := string(b)
	re := reTitle
	switch {
	case md:
		src, _ = MarkdownPage(path.Base(name), src)
	case ext == ".svg":
		re = reSVGTitle
	}
	if m := re.FindStringSubmatch(src); m != nil {
		title = strings.Join(strings.Fields(html.UnescapeString(m[1])), " ")
	}
	for _, l := range reLink.FindAllString(src, 50) {
		if m := reHref.FindStringSubmatch(l); m != nil && reIconRel.MatchString(l) {
			icon = html.UnescapeString(m[1] + m[2] + m[3])
			break
		}
	}
	return title, icon
}

// openRegular opens the file name of root, if it is a regular one.
func openRegular(root *os.Root, name string) (*os.File, error) {
	// Asked first: opening a named pipe would wait for its writer.
	fi, err := root.Stat(filepath.FromSlash(name))
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, os.ErrNotExist
	}
	return root.Open(filepath.FromSlash(name))
}

// fileVersion says what the file name is now, from sizes and times (the
// same after the server starts again): of the file alone if a picture,
// else of every file under files/, since it may use them. "" while the
// file is not there.
func fileVersion(root *os.Root, name string) string {
	fi, err := root.Stat(filepath.FromSlash(name))
	if err != nil || !fi.Mode().IsRegular() {
		return ""
	}
	h := sha256.New()
	addVersion(h, name, fi)
	if liveKind(strings.ToLower(path.Ext(name))) == liveFrame {
		left := fileWatchMax
		addFolder(h, root, "", &left)
	}
	return hex.EncodeToString(h.Sum(nil)[:12])
}

func addVersion(h hash.Hash, name string, fi os.FileInfo) {
	fmt.Fprintf(h, "%s\x00", name)
	binary.Write(h, binary.LittleEndian, []int64{fi.Size(), fi.ModTime().UnixNano()})
}

// addFolder adds what is in the folder dir ("" files/ itself) to h, at
// most left entries. Names that are never served are skipped, and a link
// to a folder is not followed.
func addFolder(h hash.Hash, root *os.Root, dir string, left *int) {
	d, err := root.Open(filepath.FromSlash(path.Join(".", dir)))
	if err != nil {
		return
	}
	entries, _ := d.ReadDir(*left + 1)
	d.Close()
	slices.SortFunc(entries, func(a, b os.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	for _, e := range entries {
		if *left <= 0 {
			return
		}
		*left--
		name := path.Join(dir, e.Name())
		if fileName(name) == "" {
			continue
		}
		if e.IsDir() {
			addFolder(h, root, name, left)
			continue
		}
		// By the root, not e.Info: a link is followed only inside files/.
		if fi, err := root.Stat(filepath.FromSlash(name)); err == nil && fi.Mode().IsRegular() {
			addVersion(h, name, fi)
		}
	}
}

// ownPage says whether r comes from a page of this server, or from no page
// at all (curl): a file in its sandbox and another site are neither.
func (s *Server) ownPage(r *http.Request) bool {
	if o := r.Header.Get("Origin"); o != "" && !s.originOK(o) {
		return false
	}
	site := r.Header.Get("Sec-Fetch-Site")
	return site == "" || site == "same-origin" || site == "none"
}

// handleFileEvents is the event stream of one file of board b (?name=):
// its fileState now, then after each change. Nothing is told while the
// file is not there. Each stream looks by itself, so with no tab open
// nothing is looked at; the shell closes it while its tab is not seen (a
// browser keeps few connections to one server).
func (s *Server) handleFileEvents(w http.ResponseWriter, r *http.Request, b *hosted) {
	if !s.ownPage(r) {
		http.Error(w, MsgBadOrigin, http.StatusForbidden)
		return
	}
	name := fileName(r.URL.Query().Get("name"))
	if name == "" || liveKind(strings.ToLower(path.Ext(name))) == "" {
		http.NotFound(w, r)
		return
	}
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "pitboard: 流せません", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(http.StatusOK)
	fmt.Fprint(w, "retry: 1000\n\n")
	fl.Flush()

	told, last, unsettled := "", "", 0
	said := time.Now()
	for first := true; ; first = false {
		start := time.Now()
		// Opened each time: files/ may be made, or made again, later.
		if root, err := os.OpenRoot(filepath.Join(b.st.Dir, FilesDir)); err == nil {
			v := fileVersion(root, name)
			if v == last || first {
				unsettled = 0
			} else {
				unsettled++
			}
			if v != "" && v != told && (unsettled == 0 || unsettled >= fileUnsettled) {
				st := fileState{V: v, Key: fileKey(b.id, name)}
				st.Title, st.Icon = fileTitle(root, name)
				j, _ := json.Marshal(st)
				fmt.Fprintf(w, "data: %s\n\n", j)
				fl.Flush()
				told, unsettled, said = v, 0, time.Now()
			}
			last = v
			root.Close()
		}
		if time.Since(said) > keepAlive {
			fmt.Fprint(w, ": still here\n\n")
			fl.Flush()
			said = time.Now()
		}
		// A slow look (a large folder, a slow disk) makes the next later.
		wait := time.NewTimer(max(FilePollInterval, 10*time.Since(start)))
		select {
		case <-r.Context().Done():
			wait.Stop()
			return
		case <-s.done:
			wait.Stop()
			return
		case <-wait.C:
		}
		if s.board(b.id) != b {
			return // forgotten, or its directory went
		}
	}
}
