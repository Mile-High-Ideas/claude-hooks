//go:build !windows

package main

import (
	"os/exec"
	"syscall"
)

// startInOwnProcessGroup makes cmd lead a new process group, so a stop
// reaches the hooks and every check under them, not just the commit itself.
func startInOwnProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// signalProcessGroup sends sig to cmd and everything in its group.
func signalProcessGroup(cmd *exec.Cmd, sig syscall.Signal) error {
	if cmd.Process == nil {
		return nil
	}
	return syscall.Kill(-cmd.Process.Pid, sig)
}

// terminateGroup asks the group to stop.
func terminateGroup(cmd *exec.Cmd) error { return signalProcessGroup(cmd, syscall.SIGTERM) }

// killGroup makes the group stop.
func killGroup(cmd *exec.Cmd) error { return signalProcessGroup(cmd, syscall.SIGKILL) }
