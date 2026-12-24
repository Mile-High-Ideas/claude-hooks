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

const askConfig = `{ "features": { "e2e": true }, "e2eConfig": { "suites": [
  { "name": "web", "paths": ["web/"] }, { "name": "phone", "paths": ["app/"], "onDemand": true } ] } }`

func TestRunWithE2EHandsTheSuitesToTheHooks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell hook")
	}
	state := isolate(t)
	agentShell(t, true) // an agent may ask: it only adds checks
	commitIdentity(t)
	repo := newRepo(t)
	seen := filepath.Join(t.TempDir(), "asked")
	hook := filepath.Join(repo, ".git", "hooks", "pre-commit")
	writeFile(t, hook, "#!/bin/sh\nprintf '%s' \"$COMMIT_QUEUE_WITH_E2E\" > "+seen+"\ngrep -c withE2E \"$COMMIT_QUEUE_CONTROL\" >> "+seen+"\n")
	if err := os.Chmod(hook, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(repo, ".pre-commit.json"), askConfig)
	git(t, repo, "add", ".pre-commit.json")

	var errOut bytes.Buffer
	if code := dispatch([]string{"run", "--with-e2e", "phone,web", "asks", repo, "-m", "feat: a"}, &bytes.Buffer{}, &errOut); code != 0 {
		t.Fatalf("run exited %d: %s", code, errOut.String())
	}
	if got := readFile(t, seen); got != "phone,web1\n" {
		t.Errorf("the hook saw %q", got)
	}
	if log, _ := runResult(t, state, repo, "asks"); !strings.Contains(log, "[run-commit] e2e asked for: phone, web") {
		t.Errorf("log does not say what was asked for:\n%s", log)
	}
}

func TestRunWithE2ERefusesWhatItCannotDo(t *testing.T) {
	isolate(t)
	agentShell(t, false)
	repo := newRepo(t)
	writeFile(t, filepath.Join(repo, ".pre-commit.json"), askConfig)
	for _, tc := range []struct{ flags, want string }{
		{"--with-e2e=tablet", `"tablet"; this commit has web, phone`},
		{"--with-e2e=", "needs the names"},
		{"--skip-e2e --with-e2e=phone", "contradict"},
	} {
		var errOut bytes.Buffer
		args := append(append([]string{"run"}, strings.Fields(tc.flags)...), "bad", repo, "-m", "feat: a")
		if code := dispatch(args, &bytes.Buffer{}, &errOut); code != 2 || !strings.Contains(errOut.String(), tc.want) {
			t.Errorf("%s: exit %d, %q; want 2 and %q", tc.flags, code, errOut.String(), tc.want)
		}
	}
}

func TestWithE2EOfAQueuedRunThatIsNotThere(t *testing.T) {
	isolate(t)
	chdir(t, newRepo(t))
	var errOut bytes.Buffer
	if code := dispatch([]string{"with-e2e", "gone", "phone"}, &bytes.Buffer{}, &errOut); code != 1 {
		t.Errorf("exit %d for a run that is not queued", code)
	}
	if code := dispatch([]string{"with-e2e", "gone"}, &bytes.Buffer{}, &errOut); code != 2 {
		t.Errorf("exit %d without a suite, want 2", code)
	}
}

func TestWithE2EUndo(t *testing.T) {
	isolate(t)
	chdir(t, newRepo(t))
	queueTickets(t, "run")
	q, _, repo, err := openQueue(".", 0)
	if err != nil {
		t.Fatal(err)
	}
	ref := commitqueue.RunRef{Name: "run", Repo: repo.CommonDir}
	if err := q.AskE2E(ref, "phone", "web"); err != nil {
		t.Fatal(err)
	}
	if code := dispatch([]string{"with-e2e", "run", "phone", "--undo"}, &bytes.Buffer{}, &bytes.Buffer{}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	ctl, err := q.ReadControl(ref)
	if err != nil || strings.Join(ctl.WithE2E, ",") != "web" {
		t.Errorf("asked for %v (%v), want web", ctl.WithE2E, err)
	}
}
