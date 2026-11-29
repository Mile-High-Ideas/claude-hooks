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
