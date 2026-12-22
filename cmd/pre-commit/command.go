package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
)

// ansiRegex matches ANSI escape sequences (colors, cursor movement, etc.)
var ansiRegex = regexp.MustCompile(`\x1b\[[0-9;]*[a-zA-Z]`)

// stripANSI removes ANSI escape codes from a string so report files are clean text.
func stripANSI(s string) string {
	return ansiRegex.ReplaceAllString(s, "")
}

// runCommand executes a command with stdout/stderr connected to os.Stdout/os.Stderr.
// It bypasses Go 1.19+ ErrDot security check for relative paths (e.g., node_modules/.bin).
func runCommand(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	// Bypass Go 1.19+ security check for relative paths (ErrDot)
	// This is safe because we trust node_modules/.bin executables
	if errors.Is(cmd.Err, exec.ErrDot) {
		cmd.Err = nil
	}
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// runCommandWithEnv executes a command with custom environment variables.
// The env map is merged with the current environment (env vars take precedence).
func runCommandWithEnv(env map[string]string, name string, args ...string) error {
	cmd := exec.Command(name, args...)
	if errors.Is(cmd.Err, exec.ErrDot) {
		cmd.Err = nil
	}
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	// Start with current environment and add/override with custom vars
	if len(env) > 0 {
		cmd.Env = os.Environ()
		for k, v := range env {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
	}

	return cmd.Run()
}

// runCommandInDir executes a command in a specific directory with stdout/stderr
// connected to os.Stdout/os.Stderr. It bypasses Go 1.19+ ErrDot security check.
func runCommandInDir(dir, name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	// Bypass Go 1.19+ security check for relative paths (ErrDot)
	if errors.Is(cmd.Err, exec.ErrDot) {
		cmd.Err = nil
	}
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// runCommandCapturedWithEnv executes a command with custom environment variables,
// capturing stdout and stderr into a combined string instead of piping to terminal.
func runCommandCapturedWithEnv(env map[string]string, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	if errors.Is(cmd.Err, exec.ErrDot) {
		cmd.Err = nil
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if len(env) > 0 {
		cmd.Env = os.Environ()
		for k, v := range env {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
	}

	err := cmd.Run()
	return stripANSI(stdout.String() + stderr.String()), err
}

// runCheckCommand executes a command of the check step in a specific directory,
// capturing stdout and stderr into a combined string instead of piping to
// terminal. A skip of step ends it (stepControl.run).
func runCheckCommand(step, dir, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	if errors.Is(cmd.Err, exec.ErrDot) {
		cmd.Err = nil
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := steps.run(step, cmd)
	return stripANSI(stdout.String() + stderr.String()), err
}

// runCommandWithOutput executes a command and returns stdout as a string.
// On error, it returns stderr content along with the error.
func runCommandWithOutput(name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		return stderr.String(), err
	}
	return stdout.String(), nil
}

// resolveCommand finds the absolute path for a command, bypassing Go 1.19+ ErrDot restriction.
// This is useful when you need to resolve a command path before execution.
func resolveCommand(name string) (string, error) {
	path, err := exec.LookPath(name)
	if err != nil {
		// If it's just the ErrDot security check, resolve to absolute path
		if errors.Is(err, exec.ErrDot) {
			// Get absolute path for the relative executable
			absPath, absErr := filepath.Abs(path)
			if absErr != nil {
				return "", err
			}
			return absPath, nil
		}
		return "", err
	}
	return path, nil
}
