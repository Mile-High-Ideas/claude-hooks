package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

// E2EConfig configures the end-to-end test check.
type E2EConfig struct {
	// Suites are the end-to-end suites; each runs when its paths change.
	Suites []E2ESuite `json:"suites"`
	// LockFile serializes suites across every repo and worktree on the
	// machine, since suites usually bind fixed ports. Defaults to
	// ~/.local/state/claude-hooks/e2e.lock.
	LockFile string `json:"lockFile"`
	// Slots lets this many suites run at once, machine-wide. Each run holds
	// one slot (1..Slots, a lock file next to LockFile named
	// e2e-slot-<n>.lock) and gets its number in E2E_SLOT, from which the
	// suite derives its own ports, simulator and so on. 0 (the default)
	// keeps the single machine-wide lock and sets no E2E_SLOT.
	Slots int `json:"slots"`
	// LockWaitSeconds is how long a suite waits for a lock or slot before
	// failing. Defaults to 1800.
	LockWaitSeconds int `json:"lockWaitSeconds"`
}

// E2ESuite is one end-to-end suite and the files that trigger it.
type E2ESuite struct {
	// Name labels the suite in output and names its report folder.
	Name string `json:"name"`
	// Paths are repo-relative directories or files; a staged file under one of
	// the directories, or equal to one of the files (a root package.json or
	// lockfile, say), runs the suite. Every suite runs under --all-files.
	Paths []string `json:"paths"`
	// Dir is the working directory for Command, relative to the repo root.
	Dir string `json:"dir"`
	// Command and Args run the suite, e.g. "bunx" ["playwright", "test"].
	Command string   `json:"command"`
	Args    []string `json:"args"`
	// Env adds environment variables for the suite (e.g. CI=true).
	Env map[string]string `json:"env"`
	// OS limits the suite to these operating systems (runtime.GOOS values,
	// e.g. ["darwin"] for an iOS simulator suite). Empty means any.
	OS []string `json:"os"`
	// TimeoutSeconds kills the suite and everything it started after this
	// long. Defaults to 900.
	TimeoutSeconds int `json:"timeoutSeconds"`
}

const (
	defaultE2ETimeoutSeconds  = 900
	defaultE2ELockWaitSeconds = 1800
)

// e2eSuitesToRun returns the suites for this OS whose paths contain a changed
// file, or every suite for this OS when all is set.
func e2eSuitesToRun(files []string, suites []E2ESuite, all bool, goos string) []E2ESuite {
	var selected []E2ESuite
	for _, suite := range suites {
		if len(suite.OS) > 0 && !slices.Contains(suite.OS, goos) {
			continue
		}
		if all {
			selected = append(selected, suite)
			continue
		}
		if slices.ContainsFunc(files, func(file string) bool { return e2ePathsMatch(suite.Paths, file) }) {
			selected = append(selected, suite)
		}
	}
	return selected
}

// e2ePathsMatch reports whether file is one of paths or lies under one of
// them. "apps/portal" and "apps/portal/" both mean the directory, and never
// match "apps/portal-docs/...".
func e2ePathsMatch(paths []string, file string) bool {
	for _, path := range paths {
		dir := strings.TrimSuffix(path, "/")
		if file == dir || strings.HasPrefix(file, dir+"/") {
			return true
		}
	}
	return false
}

// e2eStepName names a suite's step in the compact log. It starts with the
// "End-to-end tests" check's name, so the queue dashboard shows each suite as
// its own line nested under that check, as it does "Tests web" under "Tests".
func e2eStepName(suite E2ESuite) string {
	return "End-to-end tests " + suite.Name
}

// checkE2E runs each affected suite in turn, holding the machine-wide e2e lock
// (or a slot) for each one, and fails if any suite fails or times out. Each
// suite gets its own start and status line on w.
func checkE2E(w io.Writer, files []string, all bool, config E2EConfig) error {
	suites := e2eSuitesToRun(files, config.Suites, all, runtime.GOOS)
	if len(suites) == 0 {
		return nil
	}

	var failures []string
	for _, suite := range suites {
		if !compactMode() {
			_, _ = fmt.Fprintf(w, "   Running %s end-to-end tests...\n", suite.Name)
		}
		output, err := runE2ESuite(w, suite, config)
		if !compactMode() {
			_, _ = fmt.Fprint(w, output)
		}
		printStatusTo(w, e2eStepName(suite), err == nil, "")
		report := output
		if err != nil {
			report = fmt.Sprintf("%s\n\n%v", output, err)
			failures = append(failures, fmt.Sprintf("%s: %v", suite.Name, err))
		}
		_ = writeAppRunReport("e2e", e2eReportName(suite), "End-to-end: "+suite.Name, report, err != nil)
	}

	if len(failures) > 0 {
		printReportHint("e2e/")
		return fmt.Errorf("end-to-end tests failed:\n  %s", strings.Join(failures, "\n  "))
	}
	return nil
}

// E2ESlotEnv names the variable that tells a suite which slot it holds.
const E2ESlotEnv = "E2E_SLOT"

// runE2ESuite waits for the e2e lock (or a free slot), then prints the
// suite's start line and runs it with its timeout. The start comes after the
// wait so the suite's time on the dashboard is its run, not its queue.
func runE2ESuite(w io.Writer, suite E2ESuite, config E2EConfig) (string, error) {
	paths := e2eLockPaths(config)
	lock, index, err := waitForE2ELock(w, paths, e2eLockWait(config))
	if err != nil {
		return "", err
	}
	defer func() { _ = lock.Close() }()
	printStartTo(w, e2eStepName(suite))

	env := suite.Env
	if config.Slots > 0 {
		env = withSlotEnv(suite.Env, index+1)
	}
	timeout := time.Duration(suite.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = defaultE2ETimeoutSeconds * time.Second
	}
	return runWithTimeout(suite.Dir, env, timeout, suite.Command, suite.Args...)
}

// withSlotEnv returns a copy of env with E2E_SLOT set to slot.
func withSlotEnv(env map[string]string, slot int) map[string]string {
	merged := make(map[string]string, len(env)+1)
	for key, value := range env {
		merged[key] = value
	}
	merged[E2ESlotEnv] = strconv.Itoa(slot)
	return merged
}

// runWithTimeout runs a command in dir with extra env, capturing its output.
// Past the timeout it kills the command's whole process group, so servers the
// command started (a dev server, a database) do not outlive it.
func runWithTimeout(dir string, env map[string]string, timeout time.Duration, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	if errors.Is(cmd.Err, exec.ErrDot) {
		cmd.Err = nil
	}
	cmd.Dir = dir
	if len(env) > 0 {
		cmd.Env = os.Environ()
		for key, value := range env {
			cmd.Env = append(cmd.Env, key+"="+value)
		}
	}
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	startInOwnProcessGroup(cmd)

	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("start %s: %w", name, err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	select {
	case err := <-done:
		return stripANSI(output.String()), err
	case <-time.After(timeout):
		killErr := killProcessGroup(cmd)
		waitErr := <-done
		return stripANSI(output.String()), fmt.Errorf("timed out after %s (%w)", timeout, errors.Join(killErr, waitErr))
	}
}

// waitForE2ELock takes the first free lock of paths, retrying until wait runs
// out, and returns it with its index. Closing the returned file releases it;
// the files are never removed, so a waiting process always locks the same
// files.
func waitForE2ELock(w io.Writer, paths []string, wait time.Duration) (*os.File, int, error) {
	if err := os.MkdirAll(filepath.Dir(paths[0]), 0o755); err != nil {
		return nil, 0, fmt.Errorf("create e2e lock dir: %w", err)
	}
	deadline := time.Now().Add(wait)
	announced := false
	for {
		for index, path := range paths {
			if lock, err := tryLockFile(path); err == nil {
				return lock, index, nil
			}
		}
		if time.Now().After(deadline) {
			return nil, 0, fmt.Errorf("other end-to-end runs held %s for over %s", strings.Join(paths, ", "), wait)
		}
		if !announced && !compactMode() {
			_, _ = fmt.Fprintln(w, "   Waiting for another end-to-end run to finish...")
			announced = true
		}
		time.Sleep(2 * time.Second)
	}
}

// e2eLockPaths is the single lock file, or with Slots set, one file per slot
// next to it: e2e.lock becomes e2e-slot-1.lock, e2e-slot-2.lock and so on.
func e2eLockPaths(config E2EConfig) []string {
	path := e2eLockPath(config)
	if config.Slots <= 0 {
		return []string{path}
	}
	base := strings.TrimSuffix(path, filepath.Ext(path))
	paths := make([]string, config.Slots)
	for index := range paths {
		paths[index] = fmt.Sprintf("%s-slot-%d.lock", base, index+1)
	}
	return paths
}

func e2eLockPath(config E2EConfig) string {
	if config.LockFile != "" {
		return config.LockFile
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(os.TempDir(), "claude-hooks-e2e.lock")
	}
	return filepath.Join(home, ".local", "state", "claude-hooks", "e2e.lock")
}

func e2eLockWait(config E2EConfig) time.Duration {
	if config.LockWaitSeconds > 0 {
		return time.Duration(config.LockWaitSeconds) * time.Second
	}
	return defaultE2ELockWaitSeconds * time.Second
}

// e2eReportName is the suite's report folder name: its name, lowercased and
// hyphenated.
func e2eReportName(suite E2ESuite) string {
	return strings.ReplaceAll(strings.ToLower(strings.TrimSpace(suite.Name)), " ", "-")
}
