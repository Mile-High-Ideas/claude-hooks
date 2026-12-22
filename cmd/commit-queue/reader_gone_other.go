//go:build !linux && !darwin

package main

import (
	"errors"
	"os"
)

// waitForReaderGone is not needed here: workers run Linux or macOS.
func waitForReaderGone(*os.File, func() bool) (bool, error) {
	return false, errors.New("not supported on this system")
}
