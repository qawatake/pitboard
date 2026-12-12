//go:build unix

package radio

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// SocketDir is where the radios' sockets are: a directory only this user
// can enter.
func SocketDir() (string, error) {
	d := filepath.Join(os.TempDir(), fmt.Sprintf("pitboard-radio-%d", os.Getuid()))
	if err := os.MkdirAll(d, 0o700); err != nil {
		return "", err
	}
	fi, err := os.Lstat(d)
	if err != nil {
		return "", err
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !fi.IsDir() || !ok || int(st.Uid) != os.Getuid() {
		return "", fmt.Errorf("radio: %s is not this user's directory", d)
	}
	if fi.Mode().Perm() != 0o700 {
		if err := os.Chmod(d, 0o700); err != nil {
			return "", err
		}
	}
	return d, nil
}
