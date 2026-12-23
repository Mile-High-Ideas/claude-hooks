//go:build !windows

package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/milehighideas/claude-hooks/internal/checknames"
	"github.com/milehighideas/claude-hooks/internal/queuedash"
)

// inBackground runs check in the background and returns once ready exists.
func inBackground(t *testing.T, ready string, check func() error) <-chan error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- check() }()
	waitForFile(t, ready)
	return done
}

func mustEnd(t *testing.T, done <-chan error) {
	t.Helper()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("err = %v, want none for a skipped check", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the check went on after the skip")
	}
}

func TestSkipAllEndsARunningCheckAndItsCommand(t *testing.T) {
	control, _ := useSteps(t)
	useReportDir(t)
	pidFile := filepath.Join(t.TempDir(), "pid")
	var second bool
	returned := make(chan struct{})
	var out bytes.Buffer
	done := inBackground(t, pidFile, func() error {
		return runCheck(&out, "Go tests", "goTests", func() error {
			defer close(returned)
			_, err := runCheckCommand("Go tests", ".", "sh", "-c", "sleep 300 & echo $! > "+pidFile+"; wait")
			if !errors.Is(err, errStepSkipped) {
				t.Errorf("the command: %v, want errStepSkipped", err)
			}
			_, err = runCheckCommand("Go tests", ".", "true")
			second = err == nil
			printStatusTo(&bytes.Buffer{}, "Go tests", false, "1 target(s) failed")
			return errors.New("go test failed")
		})
	})
	child := readPID(t, pidFile)
	t.Cleanup(func() { _ = syscall.Kill(child, syscall.SIGKILL) })

	askSkipAll(t, control)
	mustEnd(t, done)
	control.ending.Wait()
	<-returned

	if syscall.Kill(child, 0) == nil {
		t.Error("the check's command is still running")
	}
	if second {
		t.Error("the check started another command after the skip")
	}
	step := queuedash.ParseLog(out.String()).Steps
	if len(step) != 1 || step[0].Result != queuedash.StepSkipped {
		t.Errorf("steps = %+v, want one skipped:\n%s", step, out.String())
	}
	if !strings.Contains(out.String(), "⏩ Go tests skipped on request") {
		t.Errorf("not said to be skipped on request:\n%s", out.String())
	}
}

// A check that works in this process has no command to end; it is left behind.
func TestSkipAllDoesNotWaitForACheckWithoutACommand(t *testing.T) {
	control, _ := useSteps(t)
	useReportDir(t)
	ready := filepath.Join(t.TempDir(), "ready")
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	done := inBackground(t, ready, func() error {
		return runCheck(&bytes.Buffer{}, "SRP compliance", "srp", func() error {
			_ = os.WriteFile(ready, []byte("up"), 0o644)
			<-release
			return errors.New("SRP violations found")
		})
	})
	askSkipAll(t, control)
	mustEnd(t, done)
	var late bytes.Buffer
	printStatusTo(&late, "SRP compliance", false, "3 errors")
	printWarningStatusTo(&late, "SRP compliance", "3 warnings")
	if late.Len() != 0 {
		t.Errorf("the check left behind still printed %q", late.String())
	}
}

// Ending a check that writes files would leave them half written.
func TestSkipAllLetsACheckThatWritesFilesFinish(t *testing.T) {
	control, _ := useSteps(t)
	useReportDir(t)
	ready := filepath.Join(t.TempDir(), "ready")
	release := make(chan struct{})
	finished := false
	done := inBackground(t, ready, func() error {
		return runCheck(&bytes.Buffer{}, "Convex validation", "convexValidation", func() error {
			_ = os.WriteFile(ready, []byte("up"), 0o644)
			<-release
			finished = true
			return nil
		})
	})
	askSkipAll(t, control)
	select {
	case err := <-done:
		t.Fatalf("the skip did not wait for it (%v)", err)
	case <-time.After(400 * time.Millisecond):
	}
	close(release)
	mustEnd(t, done)
	if !finished {
		t.Error("it did not finish")
	}
}

// Lint and typecheck are ended app by app, and each app's step says so.
func TestSkipAllEndsLintAndTypecheck(t *testing.T) {
	for _, tc := range []struct{ step, bin string }{{"Lint web", "oxlint"}, {"Typecheck web", "tsc"}} {
		t.Run(tc.step, func(t *testing.T) {
			control, _ := useSteps(t)
			useReportDir(t)
			app := t.TempDir()
			pidFile := filepath.Join(app, "pid")
			tool := filepath.Join(app, "node_modules", ".bin", tc.bin)
			if err := os.MkdirAll(filepath.Dir(tool), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(tool, []byte("#!/bin/sh\nsleep 300 &\necho $! > "+pidFile+"\nwait\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			apps := map[string]AppConfig{"web": {Path: app}}
			done := inBackground(t, pidFile, func() error {
				if tc.bin == "tsc" {
					return runTypecheckTo(&bytes.Buffer{}, apps, nil, true, TypecheckFilter{}, true, "bun")
				}
				return runLintTo(&bytes.Buffer{}, apps, nil, true, LintFilter{Linter: "oxlint"}, true, "bun")
			})
			child := readPID(t, pidFile)
			t.Cleanup(func() { _ = syscall.Kill(child, syscall.SIGKILL) })
			askSkipAll(t, control)
			control.endSkippedSteps()
			mustEnd(t, done)
			control.ending.Wait()
			if syscall.Kill(child, 0) == nil {
				t.Errorf("%s is still running", tc.bin)
			}
			if !control.wasSkipped(tc.step) {
				t.Errorf("%s is not marked as skipped", tc.step)
			}
		})
	}
}

// Without a skip a check's result and command output come through as before.
func TestAnEndableCheckKeepsItsResult(t *testing.T) {
	useSteps(t)
	useReportDir(t)
	failure := errors.New("go test failed")
	var out bytes.Buffer
	err := runCheck(&out, "Go tests", "goTests", func() error {
		output, err := runCheckCommand("Go tests", ".", "sh", "-c", "echo hello; exit 3")
		var exit *exec.ExitError
		if output != "hello\n" || !errors.As(err, &exit) || exit.ExitCode() != 3 {
			t.Errorf("command = %q, %v", output, err)
		}
		return failure
	})
	if !errors.Is(err, failure) || !strings.Contains(out.String(), "❌ Go tests (") {
		t.Errorf("err = %v, output:\n%s", err, out.String())
	}
}

func TestSkipRulesNameRealChecks(t *testing.T) {
	known := checknames.ByKey()
	for _, keys := range []map[string]bool{checknames.WritesFiles, hasOwnSteps} {
		for key := range keys {
			if known[key] == "" {
				t.Errorf("no check has the key %q", key)
			}
		}
	}
}
