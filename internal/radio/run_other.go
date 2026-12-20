//go:build !darwin

package radio

import (
	"errors"
)

// Supported says whether this system can run a radio.
const Supported = false

// Run is not there yet outside macOS.
func Run(argv []string, newBoard string) (int, error) {
	return 1, errors.New("pitboard radio runs on macOS only for now")
}

// TheAI: there is no radio outside macOS.
func TheAI(sock string, pid int) bool { return false }
