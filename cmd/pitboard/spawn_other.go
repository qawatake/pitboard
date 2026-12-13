//go:build !darwin

package main

import (
	"errors"
	"io"
)

func runSession(args []string, out io.Writer) error {
	return errors.New("detached radio requires macOS")
}
