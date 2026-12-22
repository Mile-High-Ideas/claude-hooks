//go:build windows

package proctree

import (
	"os"
	"time"
)

// End kills each of roots. Windows has neither SIGTERM nor a process table
// this package reads, so what they started is not reached.
func End(roots []int, _ time.Duration, _ ...int) {
	for _, pid := range roots {
		if p, err := os.FindProcess(pid); err == nil {
			_ = p.Kill()
		}
	}
}

// EndGroup does nothing: Windows has no process groups to look in.
func EndGroup(int, time.Duration) {}

// Started is not known on Windows, so nothing is ever ended there on the
// strength of a note about another run.
func Started(int) (string, error) { return "", nil }

// Children reports none on Windows.
func Children(int) []int { return nil }
