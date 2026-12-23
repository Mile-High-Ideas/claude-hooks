//go:build !windows

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/milehighideas/claude-hooks/internal/commitqueue"
)

// useSteps points the package's step control at a control file listing skip,
// rereading it at once, for the rest of the test.
func useSteps(t *testing.T, skip ...string) (*stepControl, func(...string)) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "control.json")
	write := func(names ...string) {
		t.Helper()
		data, err := json.Marshal(commitqueue.RunControl{Skip: names})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(skip...)
	control := newStepControl(path, nil)
	control.refresh = 0
	control.grace = 200 * time.Millisecond
	control.e2eGrace = 200 * time.Millisecond
	previous := steps
	steps = control
	t.Cleanup(func() { steps = previous })
	return control, write
}

func TestSkipRequested(t *testing.T) {
	control, _ := useSteps(t, "Tests mobile", "End-to-end tests", "Lint")
	tests := []struct {
		step string
		want bool
	}{
		{"Tests mobile", true},
		{"Tests portal", false},
		{"Tests", false},
		{"End-to-end tests web", true},
		{"End-to-end tests", true},
		{"Lint portal", true},
		{"Linting", false},
		{"Typecheck mobile", false},
	}
	for _, tt := range tests {
		if got := control.skipRequested(tt.step); got != tt.want {
			t.Errorf("skipRequested(%q) = %v, want %v", tt.step, got, tt.want)
		}
	}
	if newStepControl("", nil).skipRequested("Tests mobile") {
		t.Error("without a control file nothing is skipped")
	}
}

func TestBeginStepPrintsASkippedStep(t *testing.T) {
	useSteps(t, "Typecheck mobile")
	reportDir = t.TempDir()
	t.Cleanup(func() { reportDir = "" })
	var out bytes.Buffer

	if beginStep(&out, "Typecheck mobile") {
		t.Error("a skipped step should not run")
	}
	if !beginStep(&out, "Typecheck portal") {
		t.Error("an unlisted step should run")
	}
	if !strings.Contains(out.String(), "✅ Typecheck mobile (") || !strings.Contains(out.String(), ", skipped)") {
		t.Errorf("want a skipped status line:\n%s", out.String())
	}
}

func TestASkipEndsARunningStepAndItsChildren(t *testing.T) {
	control, write := useSteps(t)
	childFile := filepath.Join(t.TempDir(), "child.pid")
	cmd := exec.Command("sh", "-c", "sleep 60 & echo $! > "+childFile+"; wait")

	type result struct {
		err error
	}
	finished := make(chan result, 1)
	go func() {
		_, err := control.runCaptured("Tests mobile", cmd)
		finished <- result{err}
	}()
	waitForFile(t, childFile)
	child := readPID(t, childFile)
	t.Cleanup(func() { _ = syscall.Kill(child, syscall.SIGKILL) })

	write("Tests mobile")
	control.endSkippedSteps()

	select {
	case r := <-finished:
		if !errors.Is(r.err, errStepSkipped) {
			t.Errorf("err = %v, want errStepSkipped", r.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the skipped step kept running")
	}
	deadline := time.Now().Add(2 * time.Second)
	for syscall.Kill(child, 0) == nil {
		if time.Now().After(deadline) {
			t.Fatal("the step's background child outlived the skip")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestASkippedSuiteNeverStarts(t *testing.T) {
	useSteps(t, "Tests mobile")
	ran := false
	useTestRunner(t, func(map[string]string, string, ...string) (string, error) {
		ran = true
		return "", nil
	})

	result := runAppTestsCompact(TestRunContext{Config: TestConfig{}}, "bun", "mobile", AppConfig{Filter: "mobile"})

	if ran {
		t.Error("the skipped suite ran")
	}
	if result.err != nil {
		t.Errorf("a skipped suite should pass, got %v", result.err)
	}
}

// A suite the stop ended has failed, and its retry must not start it again.
func TestNothingStartsOnceTheRunIsStopping(t *testing.T) {
	control, _ := useSteps(t)
	started := filepath.Join(t.TempDir(), "started")
	control.beginStopping()

	_, err := control.runCaptured("Tests web", exec.Command("touch", started))
	if !errors.Is(err, errRunStopping) {
		t.Errorf("err = %v, want errRunStopping", err)
	}
	if _, err := runWithTimeout("", "", nil, suiteLimit{tests: time.Second}, "touch", started); !errors.Is(err, errRunStopping) {
		t.Errorf("err = %v, want errRunStopping", err)
	}
	if _, err := os.Stat(started); err == nil {
		t.Error("a command started while the run was stopping")
	}
}

func waitForFile(t *testing.T, path string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if data, err := os.ReadFile(path); err == nil && strings.TrimSpace(string(data)) != "" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s never appeared", path)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func readPID(t *testing.T, path string) int {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	return pid
}

// A run on another machine (a remote runner) has no control file, only the
// skip list its commit started with (commitqueue.SkipEnv).
func TestSkipRequestedFromTheStartingSkipList(t *testing.T) {
	remote := newStepControl("", commitqueue.SplitSkip("End-to-end tests"))
	if !remote.skipRequested("End-to-end tests portal") {
		t.Error("an e2e suite should be skipped from the starting list alone")
	}
	if remote.skipRequested("Tests portal") {
		t.Error("an unlisted step should run")
	}

	// On this machine both lists count.
	control, write := useSteps(t, "Lint")
	control.fixed = []string{"End-to-end tests"}
	write("Lint")
	for _, step := range []string{"Lint portal", "End-to-end tests mobile"} {
		if !control.skipRequested(step) {
			t.Errorf("%s should be skipped", step)
		}
	}
}

func TestBeginStepSaysASkipWasAskedForInCompactMode(t *testing.T) {
	useSteps(t, "End-to-end tests")
	reportDir = t.TempDir()
	t.Cleanup(func() { reportDir = "" })
	var out bytes.Buffer
	if beginStep(&out, "End-to-end tests portal") {
		t.Error("a skipped suite should not run")
	}
	if !strings.Contains(out.String(), "⏩ End-to-end tests portal skipped on request (commit-queue skip)") {
		t.Errorf("want the skipped-on-request line even in compact mode:\n%s", out.String())
	}
}
