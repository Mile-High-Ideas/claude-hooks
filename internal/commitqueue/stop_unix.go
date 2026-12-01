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
	if sameProgram(name, "commit-queue") {
		return true
	}
	self, err := os.Executable()
	return err == nil && sameProgram(name, filepath.Base(self))
}

// commLimit is how many characters of a program's name Linux keeps for ps's
// comm column (TASK_COMM_LEN, 16, less the terminating NUL).
const commLimit = 15

// sameProgram reports whether comm, a process name as ps prints it, is the
// program named program. Linux cuts comm to 15 characters, so a longer
// program name ("commit-queue.test") matches its first 15.
func sameProgram(comm, program string) bool {
	if comm == program {
		return true
	}
	return len(comm) == commLimit && len(program) > commLimit && strings.HasPrefix(program, comm)
}

// terminate sends pid SIGTERM.
func terminate(pid int) error {
	return syscall.Kill(pid, syscall.SIGTERM)
}
