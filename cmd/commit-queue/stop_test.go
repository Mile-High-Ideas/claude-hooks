//go:build !windows

package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// waitFor polls cond until it holds or timeout passes.
func waitFor(t *testing.T, timeout time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func pidAlive(pid int) bool { return syscall.Kill(pid, 0) == nil }

func TestStopEndsARunningCommitAndEverythingUnderIt(t *testing.T) {
	state := isolate(t)
	commitIdentity(t)
	repo := newRepo(t)
	chdir(t, repo)
	childFile := filepath.Join(t.TempDir(), "child.pid")
	// A hook whose check starts a background process, as a dev server would.
	// A shell's background job ignores SIGINT, so only a group-wide SIGTERM
	// reaches it.
	writeFile(t, filepath.Join(repo, ".git", "hooks", "pre-commit"),
		"#!/bin/sh\nsleep 120 &\necho $! > "+childFile+"\nwait\n")
	if err := os.Chmod(filepath.Join(repo, ".git", "hooks", "pre-commit"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(repo, "a.txt"), "a\n")
	git(t, repo, "add", "a.txt")

	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	runner := exec.Command(self, "run", "stopme", repo, "-m", "feat: never lands")
	runner.Env = append(os.Environ(), "COMMIT_QUEUE_TEST_AS_COMMAND=1")
	if err := runner.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { exited <- runner.Wait() }()
	t.Cleanup(func() { _ = runner.Process.Kill() })

	waitFor(t, 15*time.Second, "the hook's background process", func() bool {
		data, err := os.ReadFile(childFile)
		return err == nil && strings.TrimSpace(string(data)) != ""
	})
	data, _ := os.ReadFile(childFile)
	child, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = syscall.Kill(child, syscall.SIGKILL) })

	var out, errOut bytes.Buffer
	if code := dispatch([]string{"stop", "stopme"}, &out, &errOut); code != 0 {
		t.Fatalf("stop exited %d: %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "slot-1") {
		t.Errorf("stop output %q should name the freed slot", out.String())
	}

	select {
	case err := <-exited:
		t.Logf("runner exited: %v", err)
	case <-time.After(8 * time.Second):
		t.Fatal("the runner did not exit after stop")
	}
	waitFor(t, 3*time.Second, "the hook's background process to die", func() bool { return !pidAlive(child) })
	if got := git(t, repo, "log", "-1", "--format=%s"); got == "feat: never lands" {
		t.Error("the stopped commit landed")
	}
	log, exit := runResult(t, state, repo, "stopme")
	if exit != "130" {
		t.Errorf("exit file %q, want 130", exit)
	}
	for _, want := range []string{"[run-commit] stopped", "[commit-slot] stopme released slot-1"} {
		if !strings.Contains(log, want) {
			t.Errorf("log lacks %q:\n%s", want, log)
		}
	}
}

func TestStopRefusesWhatItShouldNotSignal(t *testing.T) {
	isolate(t)
	chdir(t, newRepo(t))
	// A ticket owned by a live process that is not a runner.
	other := exec.Command("sleep", "30")
	if err := other.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = other.Process.Kill(); _ = other.Wait() })
	queueTicketsOwnedBy(t, other.Process.Pid, "not-a-runner")

	var out, errOut bytes.Buffer
	if code := dispatch([]string{"stop", "missing"}, &out, &errOut); code != 1 {
		t.Errorf("stopping an unknown name: exit %d, want 1", code)
	}
	errOut.Reset()
	if code := dispatch([]string{"stop", "not-a-runner"}, &out, &errOut); code != 1 {
		t.Errorf("stopping a non-runner: exit %d, want 1", code)
	}
	if !strings.Contains(errOut.String(), "not a commit-queue runner") {
		t.Errorf("error %q should say the owner is not a runner", errOut.String())
	}
	if !pidAlive(other.Process.Pid) {
		t.Error("the non-runner owner was signalled")
	}
}
