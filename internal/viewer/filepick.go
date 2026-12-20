package viewer

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// pickTimeout is how long the file chooser may stay open: past it, the
// chooser is closed, so a chooser the person cannot see never holds the
// viewer for good.
const pickTimeout = 5 * time.Minute

// pickerHere says whether this system has the file chooser of ctrl+o
// (pickFiles): the editor's hints show ctrl+o only then. Tests set it.
var pickerHere = runtime.GOOS == "darwin"

// errNoPicker: there is no way to show the file chooser here.
var errNoPicker = errors.New("ファイルを選ぶ画面は macOS でだけ使えます")

// pickFiles shows the system's file chooser and gives the absolute paths
// of what was chosen (none when it was cancelled). Tests replace it.
var pickFiles = func(ctx context.Context) ([]string, error) {
	if runtime.GOOS != "darwin" {
		return nil, errNoPicker
	}
	if _, err := exec.LookPath("osascript"); err != nil {
		return nil, errNoPicker
	}
	var out bytes.Buffer
	c := exec.CommandContext(ctx, "osascript", "-l", "JavaScript", "-e", macPickScript)
	c.Stdout = &out
	if err := c.Run(); err != nil {
		return nil, err
	}
	var paths []string
	for p := range strings.SplitSeq(out.String(), "\x00") {
		if p != "" {
			paths = append(paths, p)
		}
	}
	return paths, nil
}

// macPickScript shows NSOpenPanel (files and folders, several at once)
// and writes the chosen paths to stdout, each ended by a NUL (a path may
// hold a newline). osascript runs it as an accessory app, so it takes no
// place in the Dock; the app that was in front before (the terminal the
// viewer runs in) is brought back to the front when the panel closes,
// whether something was chosen or not.
const macPickScript = `ObjC.import('AppKit');
function run() {
  const prev = $.NSWorkspace.sharedWorkspace.frontmostApplication;
  const app = $.NSApplication.sharedApplication;
  app.setActivationPolicy($.NSApplicationActivationPolicyAccessory);
  const p = $.NSOpenPanel.openPanel;
  p.canChooseFiles = true;
  p.canChooseDirectories = true;
  p.allowsMultipleSelection = true;
  p.message = $('pitboard: コメントに入れるファイルを選ぶ');
  app.activateIgnoringOtherApps(true);
  const ok = p.runModal == $.NSModalResponseOK;
  let s = '';
  if (ok) {
    const urls = p.URLs;
    for (let i = 0; i < urls.count; i++) s += urls.objectAtIndex(i).path.js + '\0';
  }
  if (!prev.isNil()) prev.activateWithOptions($.NSApplicationActivateIgnoringOtherApps);
  if (s !== '') $.NSFileHandle.fileHandleWithStandardOutput.writeData($(s).dataUsingEncoding($.NSUTF8StringEncoding));
}`

// pickFile is ctrl+o in the editor: the paths of the files chosen in the
// system's file chooser go in at the cursor, separated by spaces. Nothing
// happens when the chooser is cancelled.
func (a *app) pickFile() {
	if !a.canWrite() {
		return
	}
	// The viewer waits here: say so first, as nothing else is drawn until
	// the chooser closes. Keys pressed meanwhile (the terminal still takes
	// them) are dropped, not replayed into the editor afterwards.
	a.msg = "ファイルを選ぶ画面を開いています (閉じると戻ります)"
	a.render()
	ctx, cancel := context.WithTimeout(context.Background(), pickTimeout)
	defer cancel()
	paths, err := pickFiles(ctx)
	a.dropBefore = time.Now()
	a.msg = ""
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			err = fmt.Errorf("ファイルを選ぶ画面を %v で閉じました", pickTimeout)
		}
		a.msg = err.Error()
		return
	}
	if len(paths) == 0 {
		return
	}
	qs := make([]string, len(paths))
	for i, p := range paths {
		qs[i] = quotePath(p)
	}
	e := &a.in.ed
	s := strings.Join(qs, " ")
	// Apart from the words around it.
	if e.pos > 0 && !isSpace(e.text[e.pos-1]) {
		s = " " + s
	}
	if e.pos < len(e.text) && !isSpace(e.text[e.pos]) {
		s += " "
	}
	e.Insert([]rune(s)...)
}

func isSpace(r rune) bool { return r == ' ' || r == '\n' || r == '\t' || r == '　' }

// quotePath is p as it goes into a comment: as it is, or in single quotes
// when it holds a space or another character that would make where it
// ends unclear (a ' inside is written '\”, as a shell reads it).
func quotePath(p string) string {
	if !strings.ContainsFunc(p, func(r rune) bool {
		return r <= ' ' || r == '　' || strings.ContainsRune("'\"`\\$&;|<>()[]{}*?!#~", r)
	}) {
		return p
	}
	return "'" + strings.ReplaceAll(p, "'", `'\''`) + "'"
}
