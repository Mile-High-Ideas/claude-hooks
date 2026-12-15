//go:build windows

package main

import "os/exec"

// startInOwnProcessGroup is a no-op on Windows; killProcessGroup kills cmd
// alone there.
func startInOwnProcessGroup(cmd *exec.Cmd) {}

// killProcessGroup kills cmd. Child processes it started are not reached on
// Windows.
func killProcessGroup(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	return cmd.Process.Kill()
}

// terminateProcessGroup kills cmd: Windows has no SIGTERM to send it.
func terminateProcessGroup(cmd *exec.Cmd) error {
	return killProcessGroup(cmd)
}

// continueProcessGroup does nothing: nothing is frozen on Windows.
func continueProcessGroup(cmd *exec.Cmd) error { return nil }
