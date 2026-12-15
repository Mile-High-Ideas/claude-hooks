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

// terminateGroup asks the group to stop. A paused run's checks are frozen
// (SIGSTOP), and act on SIGTERM only once continued, so they are continued
// too.
func terminateGroup(cmd *exec.Cmd) error {
	err := signalProcessGroup(cmd, syscall.SIGTERM)
	_ = signalProcessGroup(cmd, syscall.SIGCONT)
	return err
}

// killGroup makes the group stop.
func killGroup(cmd *exec.Cmd) error { return signalProcessGroup(cmd, syscall.SIGKILL) }
