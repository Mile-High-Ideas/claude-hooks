//go:build windows

package main

import "os/exec"

// startInOwnProcessGroup is a no-op: Windows has no process groups to signal.
func startInOwnProcessGroup(*exec.Cmd) {}

// killGroup kills the commit process itself.
func killGroup(cmd *exec.Cmd) error { return cmd.Process.Kill() }
