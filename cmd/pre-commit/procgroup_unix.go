//go:build !windows

package main

import (
	"os/exec"
	"syscall"
)

// startInOwnProcessGroup makes cmd lead a new process group, so a Ctrl-C at
// the terminal reaches this process, which then ends its checks in order.
func startInOwnProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}
