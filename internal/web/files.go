package web

import (
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// A board's files: what the AI puts in .pitboard/<session>/files/ to show
// the person (a picture, a Markdown note, an HTML page), served at
// /s/<id>/files/<name>. Only files under files/ are served: the name may
// hold folders, but no "..", no empty or dot-led part, and no link that
// leads out (os.Root refuses it). A folder is never listed. Markdown is
// rendered to HTML here; pictures and HTML go as they are.
//
// What is served was written by the AI, maybe from what it read, so it is
// not trusted: every file goes with FileCSP, which puts it in a sandbox (an
// origin of its own, not this server's: it cannot read or change a board)
// and lets it load nothing from other sites (no fetch, no form, no picture
// or script from the web). An HTML page may run its own scripts and show
// the files beside it. What CSP cannot stop is the page going elsewhere
// itself (location = ..., <meta http-equiv=refresh>): such a page could
// carry what it holds away in that URL. In the frame of a tab (live.go) it
// can do so only when the person clicks in it. It holds only itself,
// though: it cannot read a board or another file. Markdown has no such way out (its
// HTML is shown as text, but for <details> and <summary>, and it runs no
// script of its own).

// FileCSP is the Content-Security-Policy of a board's file.
const FileCSP = "sandbox allow-scripts; default-src 'none'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; media-src 'self'; font-src 'self' data:; connect-src 'none'; form-action 'none'; base-uri 'none'; frame-ancestors 'none'"

// MarkdownCSP is the Content-Security-Policy of a Markdown file rendered:
// no script at all, only its own style and pictures.
const MarkdownCSP = "sandbox; default-src 'none'; style-src 'unsafe-inline'; img-src 'self' data:; form-action 'none'; base-uri 'none'; frame-ancestors 'none'"

// FilesDir is the folder of a board's files, in its session directory.
const FilesDir = "files"

// fileMax is the largest Markdown file rendered.
const fileMax = 1 << 20

// fileTypes is what a file is served as, by its extension; others go as
// bytes to download.
var fileTypes = map[string]string{
	".html": "text/html; charset=utf-8",
	".htm":  "text/html; charset=utf-8",
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".gif":  "image/gif",
	".webp": "image/webp",
	".svg":  "image/svg+xml",
	".txt":  "text/plain; charset=utf-8",
	".log":  "text/plain; charset=utf-8",
	".csv":  "text/plain; charset=utf-8",
	".json": "text/plain; charset=utf-8",
	".css":  "text/css; charset=utf-8",
	".js":   "text/javascript; charset=utf-8",
	".pdf":  "application/pdf",
	".mp4":  "video/mp4",
	".webm": "video/webm",
}

// fileName checks a name from the URL (after files/): "" refuses it.
func fileName(name string) string {
	if name == "" || strings.Contains(name, "\\") || strings.ContainsRune(name, 0) {
		return ""
	}
	for _, part := range strings.Split(name, "/") {
		if part == "" || strings.HasPrefix(part, ".") {
			return "" // also "." and ".."
		}
	}
	return name
}

// handleFile serves the board's file name (from the URL, after files/).
func (h *hosted) handleFile(w http.ResponseWriter, r *http.Request, name string) {
	w.Header().Set("Content-Security-Policy", FileCSP)
	name = fileName(name)
	if name == "" {
		http.NotFound(w, r)
		return
	}
	// os.Root keeps every step inside files/: ".." and a link out are
	// refused, wherever they are on the way.
	root, err := os.OpenRoot(filepath.Join(h.st.Dir, FilesDir))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer root.Close()
	f, err := openRegular(root, name) // a folder is never listed
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	ext := strings.ToLower(path.Ext(name))
	kind := liveKind(ext)
	framed := false
	if kind != "" {
		// What is answered depends on who asks (live.go).
		w.Header().Set("Vary", "Sec-Fetch-Dest")
		framed = kind == liveFrame && r.Header.Get("Sec-Fetch-Dest") == "iframe"
	}
	if ext == ".md" || ext == ".markdown" {
		if fi.Size() > fileMax {
			if framed { // the shell shows this too
				w.Header().Set("Content-Security-Policy", frameCSP(FileCSP))
			}
			http.Error(w, "pitboard: 大きすぎて表示しません", http.StatusRequestEntityTooLarge)
			return
		}
		if r.Header.Get("Sec-Fetch-Dest") == "document" {
			h.handleShell(w, r, root, name)
			return
		}
		b, err := io.ReadAll(io.LimitReader(f, fileMax))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		page, scripts := MarkdownPage(path.Base(name), string(b))
		csp := MarkdownCSP
		if scripts {
			csp = MarkdownScriptCSP(r.Host)
		}
		if framed {
			csp = frameCSP(MarkdownScriptCSP(r.Host))
			page += frameScript(fileKey(h.id, name))
		}
		w.Header().Set("Content-Security-Policy", csp)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, page)
		return
	}
	if kind != "" && r.Header.Get("Sec-Fetch-Dest") == "document" {
		h.handleShell(w, r, root, name)
		return
	}
	ct := fileTypes[ext]
	if ct == "" {
		ct = "application/octet-stream"
		w.Header().Set("Content-Disposition", "attachment")
	}
	w.Header().Set("Content-Type", ct)
	if framed {
		b, err := io.ReadAll(f)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Security-Policy", frameCSP(FileCSP))
		w.Write(addFrameScript(ext, fileKey(h.id, name), b))
		return
	}
	http.ServeContent(w, r, "", fi.ModTime(), f)
}
