package web

import (
	"embed"
	"net/http"
	"strings"
)

// Mermaid, to draw the diagrams of a board's Markdown files: its own
// prebuilt file, of the version third_party/mermaid's lockfile pins, copied
// by scripts/update-mermaid.sh (with its licenses) and embedded here. It is
// one of the scripts a Markdown page may run (MarkdownScriptCSP), and only a
// page with a ```mermaid block loads it.

//go:embed mermaid/mermaid.min.js mdjs/mermaid-init.js mdjs/copy.js mdjs/live.js mdjs/live-frame.js
var mermaidFS embed.FS

// MdJSPath is where the scripts of a Markdown page are served: Mermaid,
// what starts it, and the copy buttons of code blocks; and the scripts of
// a file's tab (live.go).
const MdJSPath = "/_md/"

// mdScripts are the files under MdJSPath, by name.
var mdScripts = map[string]string{
	"mermaid.min.js":  "mermaid/mermaid.min.js",
	"mermaid-init.js": "mdjs/mermaid-init.js",
	"copy.js":         "mdjs/copy.js",
	"live.js":         "mdjs/live.js",
	"live-frame.js":   "mdjs/live-frame.js",
}

// handleMdJS serves a script of mdScripts (name: after MdJSPath).
func handleMdJS(w http.ResponseWriter, r *http.Request, name string) {
	f, ok := mdScripts[name]
	if !ok {
		http.NotFound(w, r)
		return
	}
	b, err := mermaidFS.ReadFile(f)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Write(b)
}

// MarkdownScriptCSP is the Content-Security-Policy of a Markdown page
// with a code block or a diagram: MarkdownCSP, but with scripts from
// MdJSPath of this server (host: the request's, checked by guard) and
// nothing else. The file's own HTML is text, so it can add none.
func MarkdownScriptCSP(host string) string {
	return strings.Replace(strings.Replace(MarkdownCSP, "sandbox;", "sandbox allow-scripts;", 1),
		"default-src 'none';", "default-src 'none'; script-src http://"+host+MdJSPath+";", 1)
}
