//go:build !unix

package radio

import "errors"

// SocketDir is not there outside Unix.
func SocketDir() (string, error) { return "", errors.New("pitboard radio needs a Unix system") }
