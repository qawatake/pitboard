//go:build !darwin

package radio

import (
	"errors"
	"io"
)

// Supported says whether this system can run a radio.
const Supported = false

// Run is not there yet outside macOS.
func Run(argv []string, stderr io.Writer) (int, error) {
	return 1, errors.New("pitboard radio runs on macOS only for now")
}
