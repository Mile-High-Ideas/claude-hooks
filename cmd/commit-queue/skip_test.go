package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/milehighideas/claude-hooks/internal/commitqueue"
)

func TestSkipRefusesAnAgent(t *testing.T) {
	isolate(t)
	chdir(t, newRepo(t))
	queueTickets(t, "run")
	agentShell(t, true)

	var out, errOut bytes.Buffer
	if code := dispatch([]string{"skip", "run", "Tests mobile"}, &out, &errOut); code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	if !strings.Contains(errOut.String(), "an agent may not skip") {
		t.Errorf("error %q should say why", errOut.String())
	}
	q, _, repo, err := openQueue(".", 0)
	if err != nil {
		t.Fatal(err)
	}
	if ctl, _ := q.ReadControl(commitqueue.RunRef{Name: "run", Repo: repo.CommonDir}); len(ctl.Skip) != 0 {
		t.Errorf("an agent's skip was recorded: %v", ctl.Skip)
	}
}

func TestSkipRecordsStepsForAPerson(t *testing.T) {
	isolate(t)
	chdir(t, newRepo(t))
	queueTickets(t, "run")
	agentShell(t, false)

	var out, errOut bytes.Buffer
	for _, args := range [][]string{{"skip", "run", "Tests mobile", "Lint"}, {"skip", "run", "Lint", "End-to-end tests"}} {
		if code := dispatch(args, &out, &errOut); code != 0 {
			t.Fatalf("%v exited %d: %s", args, code, errOut.String())
		}
	}
	if code := dispatch([]string{"skip", "missing", "Lint"}, &out, &errOut); code != 1 {
		t.Errorf("skipping for a run not in the queue: exit %d, want 1", code)
	}

	q, _, repo, err := openQueue(".", 0)
	if err != nil {
		t.Fatal(err)
	}
	ctl, err := q.ReadControl(commitqueue.RunRef{Name: "run", Repo: repo.CommonDir})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(ctl.Skip, ","); got != "Tests mobile,Lint,End-to-end tests" {
		t.Errorf("skip list %q", got)
	}
}

func TestRunHandsItsHooksTheControlFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell hook")
	}
	state := isolate(t)
	commitIdentity(t)
	repo := newRepo(t)
	seen := filepath.Join(t.TempDir(), "control-path")
	hook := filepath.Join(repo, ".git", "hooks", "pre-commit")
	writeFile(t, hook, "#!/bin/sh\necho \"$COMMIT_QUEUE_CONTROL\" > "+seen+"\n")
	if err := os.Chmod(hook, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(repo, "a.txt"), "a\n")
	git(t, repo, "add", "a.txt")

	if code := runCommit("handoff", repo, []string{"-m", "feat: a"}, 0, runOptions{}); code != 0 {
		t.Fatalf("runCommit = %d", code)
	}
	if _, exit := runResult(t, state, repo, "handoff"); exit != "0" {
		t.Fatalf("exit %q", exit)
	}

	chdir(t, repo)
	q, _, info, err := openQueue(".", 0)
	if err != nil {
		t.Fatal(err)
	}
	want := q.ControlPath(commitqueue.RunRef{Name: "handoff", Repo: info.CommonDir})
	if got := strings.TrimSpace(readFile(t, seen)); got != want {
		t.Errorf("hook saw %q, want %q", got, want)
	}
	if _, err := os.Stat(want); err == nil {
		t.Error("the control file outlived the run")
	}
}
