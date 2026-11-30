//go:build windows

package main

import (
	"os"
	"os/exec"
)

// startInOwnProcessGroup is a no-op: Windows has no process groups to signal.
func startInOwnProcessGroup(*exec.Cmd) {}

// terminateGroup interrupts the commit process itself, the most Windows allows.
func terminateGroup(cmd *exec.Cmd) error { return cmd.Process.Signal(os.Interrupt) }

// killGroup kills the commit process itself.
func killGroup(cmd *exec.Cmd) error { return cmd.Process.Kill() }
