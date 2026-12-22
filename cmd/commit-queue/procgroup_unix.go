//go:build !windows

package main

import (
	"os/exec"
	"syscall"
)

// startInOwnProcessGroup makes cmd lead a new process group, apart from the
// runner's, so a Ctrl-C meant for the runner does not also reach the commit.
func startInOwnProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// killGroup kills cmd's process group.
func killGroup(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
}
