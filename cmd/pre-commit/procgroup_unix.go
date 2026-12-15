//go:build !windows

package main

import (
	"os/exec"
	"syscall"
)

// startInOwnProcessGroup makes cmd lead a new process group, so
// killProcessGroup reaches the servers it starts as well as cmd itself.
func startInOwnProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// killProcessGroup kills cmd and every process in its group.
func killProcessGroup(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
}

// terminateProcessGroup asks cmd and every process in its group to stop.
func terminateProcessGroup(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
}

// continueProcessGroup lets cmd's group go on if a pause froze it, so a
// SIGTERM sent to it is handled now rather than at the resume.
func continueProcessGroup(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	return syscall.Kill(-cmd.Process.Pid, syscall.SIGCONT)
}
