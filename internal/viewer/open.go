package viewer

import (
	"os/exec"
	"runtime"
)

// openCommand is the OS's command that opens a URL with the app it
// belongs to (a browser, or the app of its own scheme).
func openCommand() string {
	if runtime.GOOS == "darwin" {
		return "open"
	}
	return "xdg-open"
}

// startOpen hands url to the OS's open command, as its one argument (no
// shell), without waiting for it; its output goes nowhere, so it cannot
// write over the screen. Tests replace it.
var startOpen = func(url string) error {
	cmd := exec.Command(openCommand(), url)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// openURL opens an outside link (a Door's URL, g and its digit).
// It is the URL the title's OSC 8 carries (safeURL), so the click and the
// digit open the same thing.
func (a *app) openURL(url string) error { return startOpen(safeURL(url)) }
