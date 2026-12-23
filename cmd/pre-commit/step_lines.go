package main

import (
	"fmt"
	"io"
	"os"
)

// StepsFileEnv names the variable commit-queue sets to a file next to the run's
// log. Each step line goes there as well as to the output: a hook may hold back
// the output of a part it runs beside another, such as this machine's e2e
// suites beside a worker's checks, and print it only at the end. The dashboard
// reads the file while the run goes on.
const StepsFileEnv = "COMMIT_QUEUE_STEPS_FILE"

// stepLine prints a step's start, status or skip line.
func stepLine(w io.Writer, format string, args ...any) {
	line := fmt.Sprintf(format, args...)
	_, _ = io.WriteString(w, line)
	path := os.Getenv(StepsFileEnv)
	if path == "" {
		return
	}
	// Appended whole, in one write: two pre-commits of one run may share it.
	// Failing to is no reason to fail a check.
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	_, _ = file.WriteString(line)
	_ = file.Close()
}
