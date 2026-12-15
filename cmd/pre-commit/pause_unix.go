//go:build !windows

package main

import (
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

// listProcesses reads the process table with ps, which macOS and Linux
// both have. A failure is an empty table: nothing is frozen.
func listProcesses() []processEntry {
	out, err := exec.Command("ps", "-A", "-o", "pid=", "-o", "ppid=").Output()
	if err != nil {
		return nil
	}
	var entries []processEntry
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		pid, err1 := strconv.Atoi(fields[0])
		ppid, err2 := strconv.Atoi(fields[1])
		if err1 == nil && err2 == nil {
			entries = append(entries, processEntry{pid: pid, ppid: ppid})
		}
	}
	return entries
}

// stopProcess freezes pid (SIGSTOP, which it cannot catch or ignore).
func stopProcess(pid int) error { return syscall.Kill(pid, syscall.SIGSTOP) }

// continueProcess lets a frozen pid go on.
func continueProcess(pid int) error { return syscall.Kill(pid, syscall.SIGCONT) }
