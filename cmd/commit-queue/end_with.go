package main

import (
	"io"
	"os"
	"os/signal"
	"strconv"
	"syscall"

	"github.com/milehighideas/claude-hooks/internal/commitqueue"
	"github.com/milehighideas/claude-hooks/internal/proctree"
)

// workerEndWith ends process args[0], with everything under it, once whoever
// reads this command's output is gone. On a worker that is the ssh connection
// of the run: sshd does not signal a run whose client was stopped, so its
// checks would go on, holding the slot, for a commit that is over. It returns
// when that process ends by itself.
func workerEndWith(args []string, errOut io.Writer) int {
	if len(args) != 1 {
		say(errOut, "%s", workerUsage)
		return 2
	}
	pid, err := strconv.Atoi(args[0])
	if err != nil || pid <= 1 {
		say(errOut, "end-with: %q is not a process id\n", args[0])
		return 2
	}
	process, err := identify(pid)
	if err != nil {
		say(errOut, "end-with: %v\n", err)
		return 1
	}
	closed, err := waitForReaderGone(os.Stdout, func() bool { return !commitqueue.ProcessAlive(pid) })
	if err != nil {
		say(errOut, "end-with: %v\n", err)
		return 1
	}
	if !closed {
		return 0
	}
	if same, err := process.running(); err == nil && !same {
		return 0
	}
	// The run ends its watcher when it exits (worker_release_slot), which here
	// is while the rest of it is still frozen or yet to end. Dying now would
	// leave those processes behind, frozen for good.
	signal.Ignore(syscall.SIGTERM, syscall.SIGHUP)
	proctree.End([]int{pid}, stopGrace)
	return 0
}
