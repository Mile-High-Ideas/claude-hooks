//go:build windows

package main

import "os/exec"

// startInOwnProcessGroup is a no-op on Windows.
func startInOwnProcessGroup(cmd *exec.Cmd) {}
