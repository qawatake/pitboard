package web

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// The embedded Mermaid is the version third_party/mermaid's lockfile pins
// (scripts/update-mermaid.sh was run after the version was raised), and
// its bytes are what that script copied (no hand edit).
func TestMermaidMatchesLockfile(t *testing.T) {
	b, err := os.ReadFile("../../third_party/mermaid/package-lock.json")
	if err != nil {
		t.Fatal(err)
	}
	var lock struct {
		Packages map[string]struct{ Version string } `json:"packages"`
	}
	if err := json.Unmarshal(b, &lock); err != nil {
		t.Fatal(err)
	}
	want := lock.Packages["node_modules/mermaid"].Version
	js, _ := mermaidFS.ReadFile("mermaid/mermaid.min.js")
	if want == "" || !strings.Contains(string(js), `"`+want+`"`) {
		t.Fatalf("internal/web/mermaid/mermaid.min.js is not mermaid %q of the lockfile: run sh scripts/update-mermaid.sh", want)
	}
	sum, err := os.ReadFile("mermaid/mermaid.min.js.sha256")
	if err != nil {
		t.Fatal(err)
	}
	h := sha256.Sum256(js)
	if got := hex.EncodeToString(h[:]); !strings.HasPrefix(string(sum), got+" ") {
		t.Fatalf("mermaid.min.js is %s, not what update-mermaid.sh copied (%s): run sh scripts/update-mermaid.sh", got, strings.Fields(string(sum))[0])
	}
}

// A Markdown page with a diagram loads Mermaid, one with a code block the
// copy buttons, and either may run scripts from MdJSPath only; one with
// neither loads nothing and runs no script.
func TestMermaidPage(t *testing.T) {
	f := setup(t)
	f.put("d.md", "```mermaid\ngraph LR; A-->B\n```\n<script>x</script>")
	f.put("p.md", "# plain")
	resp, body := f.getFile(f.base+"/files/d.md", nil)
	csp := resp.Header.Get("Content-Security-Policy")
	if !strings.Contains(body, `<pre class="mermaid">graph LR; A--&gt;B</pre>`) || !strings.Contains(body, `<script src="/_md/mermaid.min.js">`) {
		t.Errorf("diagram page:\n%s", body)
	}
	if !strings.Contains(csp, "script-src http://"+f.host+"/_md/;") || strings.Contains(csp, "unsafe-inline' 'self") || strings.Contains(csp, "allow-same-origin") {
		t.Errorf("diagram CSP: %s", csp)
	}
	if strings.Contains(body, "<script>x</script>") {
		t.Errorf("the file's own script came through")
	}
	resp, body = f.getFile(f.base+"/files/p.md", nil)
	if resp.Header.Get("Content-Security-Policy") != MarkdownCSP || strings.Contains(body, "<script") {
		t.Errorf("plain page loads a script: %s", resp.Header.Get("Content-Security-Policy"))
	}
	for p, ok := range map[string]bool{"/_md/mermaid.min.js": true, "/_md/mermaid-init.js": true, "/_md/copy.js": true, "/_md/LICENSE": false, "/_md/../main.js": false, "/_md/": false} {
		if resp, _ := f.getFile(p, nil); (resp.StatusCode == 200) != ok {
			t.Errorf("%s: %d", p, resp.StatusCode)
		}
	}
}

func TestCodeBlockLoadsCopy(t *testing.T) {
	page, scripts := MarkdownPage("x", "```go\nx\n```")
	if !scripts || !strings.Contains(page, `<script src="/_md/copy.js">`) || strings.Contains(page, "mermaid.min.js") {
		t.Errorf("code page:\n%s", page)
	}
}
