//go:build !windows

package commitqueue

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// isCommitQueueProcess reports whether pid runs the commit-queue program:
// a binary named commit-queue, or the same program as this process (the
// CLI or dashboard doing the stopping, or a test binary standing in for
// it). Anything else, such as the shell that `commit-queue acquire` gave
// the slot to, is refused.
func isCommitQueueProcess(pid int) bool {
	out, err := exec.Command("ps", "-o", "comm=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return false
	}
	name := filepath.Base(strings.TrimSpace(string(out)))
	if name == "commit-queue" {
		return true
	}
	self, err := os.Executable()
	return err == nil && name == filepath.Base(self)
}

// terminate sends pid SIGTERM.
func terminate(pid int) error {
	return syscall.Kill(pid, syscall.SIGTERM)
}
