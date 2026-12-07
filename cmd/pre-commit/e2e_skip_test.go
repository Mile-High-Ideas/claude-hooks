//go:build !windows

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// watchSteps runs the step watcher, as main does, for the rest of the test.
func watchSteps(t *testing.T) {
	t.Helper()
	done := make(chan struct{})
	go steps.watch(done)
	t.Cleanup(func() { close(done) })
}

// checkE2EAsync runs checkE2E in the background and returns its output and
// error once it ends.
func checkE2EAsync(files []string, config E2EConfig) <-chan e2eOutcome {
	result := make(chan e2eOutcome, 1)
	go func() {
		var out bytes.Buffer
		err := checkE2E(&out, files, false, config)
		result <- e2eOutcome{out.String(), err}
	}()
	return result
}

type e2eOutcome struct {
	output string
	err    error
}

func awaitE2E(t *testing.T, result <-chan e2eOutcome) e2eOutcome {
	t.Helper()
	select {
	case outcome := <-result:
		return outcome
	case <-time.After(20 * time.Second):
		t.Fatal("checkE2E did not end after the skip")
		return e2eOutcome{}
	}
}

// A skip that arrives mid-run (the dashboard's Skip e2e on a running commit)
// ends the suite that is running, with every process it started, skips the
// one that has not started, and leaves the one that already passed as it
// was. The skipped suites record no pass; the check does not fail.
func TestCheckE2ESkipAskedMidRun(t *testing.T) {
	stage := newE2ERepo(t)
	stage("apps/web/a.ts", "one")
	reportDir = t.TempDir()
	t.Cleanup(func() { reportDir = "" })
	_, writeControl := useSteps(t)
	watchSteps(t)

	tmp := t.TempDir()
	started := filepath.Join(tmp, "slow-started")
	childPID := filepath.Join(tmp, "slow-child.pid")
	laterRan := filepath.Join(tmp, "later-ran")
	config := E2EConfig{
		LockFile:    filepath.Join(tmp, "e2e.lock"),
		CachePasses: true,
		Suites: []E2ESuite{
			{Name: "done", Paths: []string{"apps/web/"}, Command: "true"},
			{Name: "slow", Paths: []string{"apps/web/"}, Command: "sh", Args: []string{"-c",
				"sleep 60 & echo $! > " + childPID + "; echo up > " + started + "; wait"}},
			{Name: "later", Paths: []string{"apps/web/"}, Command: "touch", Args: []string{laterRan}},
		},
	}

	result := checkE2EAsync([]string{"apps/web/a.ts"}, config)
	waitForFile(t, started)
	writeControl("End-to-end tests")
	outcome := awaitE2E(t, result)

	if outcome.err != nil {
		t.Fatalf("a skip is not a failure: %v\n%s", outcome.err, outcome.output)
	}
	for _, want := range []string{
		"✅ End-to-end tests done (",
		"⏩ End-to-end tests slow skipped on request",
		"⏩ End-to-end tests later skipped on request",
	} {
		if !strings.Contains(outcome.output, want) {
			t.Errorf("output lacks %q:\n%s", want, outcome.output)
		}
	}
	if strings.Contains(outcome.output, "❌") {
		t.Errorf("a skipped suite printed as failed:\n%s", outcome.output)
	}
	if _, err := os.Stat(laterRan); err == nil {
		t.Error("the suite that had not started ran anyway")
	}
	assertGone(t, childPID)

	passes, _ := os.ReadDir(e2ePassStore(config))
	if len(passes) != 1 {
		t.Errorf("want only the finished suite's pass, got %d records", len(passes))
	}
}

// A suite still waiting for the e2e lock gives up as soon as it is skipped.
func TestCheckE2ESkipWhileWaitingForTheLock(t *testing.T) {
	stage := newE2ERepo(t)
	stage("apps/web/a.ts", "one")
	reportDir = t.TempDir()
	t.Cleanup(func() { reportDir = "" })
	_, writeControl := useSteps(t)
	watchSteps(t)

	tmp := t.TempDir()
	lockFile := filepath.Join(tmp, "e2e.lock")
	held, err := tryLockFile(lockFile)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = held.Close() }()
	ran := filepath.Join(tmp, "ran")
	config := E2EConfig{
		LockFile:        lockFile,
		LockWaitSeconds: 60,
		Suites:          []E2ESuite{{Name: "web", Paths: []string{"apps/web/"}, Command: "touch", Args: []string{ran}}},
	}

	result := checkE2EAsync([]string{"apps/web/a.ts"}, config)
	time.Sleep(300 * time.Millisecond)
	writeControl("End-to-end tests web")
	outcome := awaitE2E(t, result)

	if outcome.err != nil {
		t.Fatalf("a skip is not a failure: %v\n%s", outcome.err, outcome.output)
	}
	if !strings.Contains(outcome.output, "⏩ End-to-end tests web skipped on request") {
		t.Errorf("want the skipped line:\n%s", outcome.output)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("the suite ran after being skipped")
	}
}

// assertGone fails unless the process whose pid is in path has exited.
func assertGone(t *testing.T, path string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if syscall.Kill(pid, 0) != nil {
			return
		}
	}
	_ = syscall.Kill(pid, syscall.SIGKILL)
	t.Errorf("the skipped suite's child %d outlived it", pid)
}
