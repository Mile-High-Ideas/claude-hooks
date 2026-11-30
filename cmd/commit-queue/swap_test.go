//go:build !windows

package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// startRunner runs this test binary as `commit-queue run name worktree`.
func startRunner(t *testing.T, name, worktree, message string) <-chan error {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(self, "run", name, worktree, "-m", message)
	cmd.Env = append(os.Environ(), "COMMIT_QUEUE_TEST_AS_COMMAND=1", "COMMIT_QUEUE_SLOTS=1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	return exited
}

func lineCount(path string) int {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	return strings.Count(string(data), "\n")
}

func waitExit(t *testing.T, exited <-chan error, who string) {
	t.Helper()
	select {
	case err := <-exited:
		if err != nil {
			t.Fatalf("%s exited with %v", who, err)
		}
	case <-time.After(20 * time.Second):
		t.Fatalf("%s did not finish", who)
	}
}

func TestSwapGivesTheSlotToTheWaiterAndRerunsTheOther(t *testing.T) {
	state := isolate(t)
	commitIdentity(t)
	t.Setenv("COMMIT_QUEUE_SLOTS", "1")
	repo := newRepo(t)
	other := filepath.Join(t.TempDir(), "other")
	git(t, repo, "worktree", "add", "-q", "-b", "other", other)
	chdir(t, repo)

	scratch := t.TempDir()
	started := filepath.Join(scratch, "a-started")
	goFile := filepath.Join(scratch, "go")
	// Run a's hook holds its slot until the test says go; b's passes at once.
	hook := filepath.Join(repo, ".git", "hooks", "pre-commit")
	writeFile(t, hook, "#!/bin/sh\nif [ \"$COMMIT_QUEUE_RUN\" = a ]; then\n  echo started >> "+started+
		"\n  while [ ! -f "+goFile+" ]; do sleep 0.1; done\nfi\n")
	if err := os.Chmod(hook, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(repo, "a.txt"), "a\n")
	git(t, repo, "add", "a.txt")
	writeFile(t, filepath.Join(other, "b.txt"), "b\n")
	git(t, other, "add", "b.txt")

	runA := startRunner(t, "a", repo, "feat: a")
	waitFor(t, 15*time.Second, "a to hold the slot", func() bool { return lineCount(started) == 1 })
	runB := startRunner(t, "b", other, "feat: b")
	waitFor(t, 15*time.Second, "b to wait", func() bool {
		q, _, _, err := openQueue(".", 1)
		if err != nil {
			return false
		}
		snap, err := q.Snapshot()
		return err == nil && len(snap.Waiting) == 1
	})

	var out, errOut bytes.Buffer
	if code := dispatch([]string{"swap", "a", "b"}, &out, &errOut); code != 0 {
		t.Fatalf("swap exited %d: %s", code, errOut.String())
	}

	waitExit(t, runB, "b")
	waitFor(t, 15*time.Second, "a to run its hook again", func() bool { return lineCount(started) == 2 })
	writeFile(t, goFile, "")
	waitExit(t, runA, "a")

	if got := git(t, repo, "log", "-1", "--format=%s", "main"); got != "feat: a" {
		t.Errorf("main's last commit %q, want feat: a", got)
	}
	if got := git(t, repo, "log", "-1", "--format=%s", "other"); got != "feat: b" {
		t.Errorf("other's last commit %q, want feat: b", got)
	}
	logA, exitA := runResult(t, state, repo, "a")
	if exitA != "0" {
		t.Errorf("a's exit file %q, want 0", exitA)
	}
	for _, want := range []string{"[run-commit] requeued: back in line at #2", "[run-commit] stopped"} {
		if !strings.Contains(logA, want) {
			t.Errorf("a's log lacks %q:\n%s", want, logA)
		}
	}
	if strings.Count(logA, "holds slot-1") != 2 {
		t.Errorf("a should hold the slot twice:\n%s", logA)
	}
}

func TestRequeueRefusesAWaitingRun(t *testing.T) {
	isolate(t)
	chdir(t, newRepo(t))
	queueTickets(t, "waiting")
	var out, errOut bytes.Buffer
	if code := dispatch([]string{"requeue", "waiting"}, &out, &errOut); code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	if !strings.Contains(errOut.String(), "move it instead") {
		t.Errorf("error %q should point at move", errOut.String())
	}
}
