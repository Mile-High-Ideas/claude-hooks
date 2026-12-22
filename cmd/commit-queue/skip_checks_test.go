package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/milehighideas/claude-hooks/internal/commitqueue"
)

// runBehindAHeldSlot queues a commit of a.txt behind a held slot, in a repo whose
// pre-commit hook writes a file and fails. It returns once the run waits.
func runBehindAHeldSlot(t *testing.T, message string) (state, repo, hookRan string, code <-chan int) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell hook")
	}
	state = isolate(t)
	t.Setenv("COMMIT_QUEUE_SLOTS", "1")
	commitIdentity(t)
	repo = newRepo(t)
	chdir(t, repo)
	hookRan = filepath.Join(t.TempDir(), "hook-ran")
	hook := filepath.Join(repo, ".git", "hooks", "pre-commit")
	writeFile(t, hook, "#!/bin/sh\ntouch "+hookRan+"\nexit 1\n")
	writeFile(t, filepath.Join(repo, "a.txt"), "staged\n")
	git(t, repo, "add", "a.txt")
	writeFile(t, filepath.Join(repo, "a.txt"), "edited later\n")

	q, _, _, err := openQueue(repo, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.Acquire(context.Background(), commitqueue.Caller{Name: "busy", Repo: "/elsewhere"}, nil, nil); err != nil {
		t.Fatal(err)
	}
	done := make(chan int, 1)
	go func() { done <- runCommit("skipped", repo, []string{"-m", message}, 0, runOptions{}) }()
	deadline := time.Now().Add(10 * time.Second)
	for {
		snap, err := q.Snapshot()
		if err != nil {
			t.Fatal(err)
		}
		if len(snap.Waiting) == 1 {
			return state, repo, hookRan, done
		}
		if time.Now().After(deadline) {
			t.Fatal("the run never joined the line")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func finish(t *testing.T, code <-chan int) int {
	t.Helper()
	select {
	case c := <-code:
		return c
	case <-time.After(20 * time.Second):
		t.Fatal("the run did not finish")
		return 0
	}
}

func TestSkipAllCommitsAWaitingRunWithoutItsHooks(t *testing.T) {
	state, repo, hookRan, code := runBehindAHeldSlot(t, "feat: a")
	agentShell(t, false)
	var out, errOut bytes.Buffer
	if got := dispatch([]string{"skip", "skipped", "--all"}, &out, &errOut); got != 0 {
		t.Fatalf("skip --all exited %d: %s", got, errOut.String())
	}
	if got := finish(t, code); got != 0 {
		t.Errorf("run exited %d, want 0", got)
	}
	log, exit := runResult(t, state, repo, "skipped")
	if exit != "0" || !strings.Contains(log, "all checks skipped on request") || strings.Contains(log, "holds slot") {
		t.Errorf("exit %q, log:\n%s", exit, log)
	}
	if _, err := os.Stat(hookRan); err == nil {
		t.Error("the pre-commit hook ran")
	}
	if got := git(t, repo, "log", "--format=%s"); got != "feat: a\ninitial" {
		t.Errorf("history %q, want exactly one new commit", got)
	}
	if got := git(t, repo, "show", "HEAD:a.txt"); got != "staged" {
		t.Errorf("committed %q, want what was staged", got)
	}
}

func TestSkipAllReportsACommitThatGitRefuses(t *testing.T) {
	state, repo, _, code := runBehindAHeldSlot(t, "")
	agentShell(t, false)
	var out, errOut bytes.Buffer
	if got := dispatch([]string{"skip", "skipped", "--all"}, &out, &errOut); got != 0 {
		t.Fatalf("skip --all exited %d: %s", got, errOut.String())
	}
	if got := finish(t, code); got == 0 {
		t.Error("a commit git refused (empty message) counted as success")
	}
	if _, exit := runResult(t, state, repo, "skipped"); exit == "0" {
		t.Error("exit file says 0 for a failed commit")
	}
	if got := git(t, repo, "log", "--format=%s"); got != "initial" {
		t.Errorf("history %q, want no new commit", got)
	}
}

func TestSkipAllRefusals(t *testing.T) {
	_, repo, _, code := runBehindAHeldSlot(t, "feat: a")
	q, _, info, err := openQueue(repo, 0)
	if err != nil {
		t.Fatal(err)
	}
	skip := func(args ...string) (int, string) {
		var out, errOut bytes.Buffer
		got := dispatch(append([]string{"skip"}, args...), &out, &errOut)
		return got, errOut.String()
	}
	agentShell(t, true)
	if got, msg := skip("skipped", "--all"); got != 1 || !strings.Contains(msg, "an agent may not skip") {
		t.Errorf("agent: %d %q", got, msg)
	}
	agentShell(t, false)
	if got, _ := skip("skipped", "--all", "Lint"); got != 2 {
		t.Errorf("--all with a step: exit %d, want 2", got)
	}
	if ctl, err := q.ReadControl(commitqueue.RunRef{Name: "skipped", Repo: info.CommonDir}); err != nil || ctl.SkipChecks || len(ctl.Skip) != 0 {
		t.Errorf("a refused skip was recorded: %+v, %v", ctl, err)
	}

	// Once it has a slot its checks run (and fail, here): too late to skip.
	if _, err := q.Release("busy", "/elsewhere"); err != nil {
		t.Fatal(err)
	}
	if got := finish(t, code); got == 0 {
		t.Error("the unskipped run should fail its hook")
	}
	if got, _ := skip("skipped", "--all"); got != 1 {
		t.Errorf("a finished run: exit %d, want 1", got)
	}
	if _, err := q.Acquire(context.Background(), commitqueue.Caller{Name: "runs", Repo: info.CommonDir, CanSkipChecks: true}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if got, msg := skip("runs", "--all"); got != 1 || !strings.Contains(msg, "checks have started") {
		t.Errorf("a running run: %d %q", got, msg)
	}
}
