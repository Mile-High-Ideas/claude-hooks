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

// skipEnvRepo is a repo with a staged file and a pre-commit hook that
// writes the COMMIT_QUEUE_SKIP it was given to the returned path.
func skipEnvRepo(t *testing.T) (repo, seen string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell hook")
	}
	commitIdentity(t)
	repo = newRepo(t)
	seen = filepath.Join(t.TempDir(), "skip-env")
	hook := filepath.Join(repo, ".git", "hooks", "pre-commit")
	writeFile(t, hook, "#!/bin/sh\nprintf '%s' \"$COMMIT_QUEUE_SKIP\" > "+seen+"\n")
	if err := os.Chmod(hook, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(repo, "a.txt"), "a\n")
	git(t, repo, "add", "a.txt")
	return repo, seen
}

func TestRunSkipE2EHandsTheSkipToTheHooks(t *testing.T) {
	state := isolate(t)
	agentShell(t, false)
	repo, seen := skipEnvRepo(t)
	writeFile(t, filepath.Join(repo, ".pre-commit.json"), `{ "features": { "e2e": true } }`)

	var errOut bytes.Buffer
	if code := dispatch([]string{"run", "--skip-e2e", "no-e2e", repo, "-m", "feat: a"}, &bytes.Buffer{}, &errOut); code != 0 {
		t.Fatalf("run exited %d: %s", code, errOut.String())
	}
	if got := readFile(t, seen); got != "End-to-end tests" {
		t.Errorf("hook saw COMMIT_QUEUE_SKIP=%q, want End-to-end tests", got)
	}
	log, exit := runResult(t, state, repo, "no-e2e")
	if exit != "0" {
		t.Errorf("exit %q", exit)
	}
	for _, want := range []string{
		"[run-commit] skipping on request: End-to-end tests",
		"[run-commit] e2e skipped: no e2e pass is recorded",
	} {
		if !strings.Contains(log, want) {
			t.Errorf("log lacks %q:\n%s", want, log)
		}
	}
}

func TestRunWithoutSkipsSetsNoSkipEnv(t *testing.T) {
	isolate(t)
	repo, seen := skipEnvRepo(t)
	if code := runCommit("plain", repo, []string{"-m", "feat: a"}, 0, runOptions{}); code != 0 {
		t.Fatalf("runCommit = %d", code)
	}
	if got := readFile(t, seen); got != "" {
		t.Errorf("hook saw COMMIT_QUEUE_SKIP=%q, want none", got)
	}
}

// A control file a dead run of the same name left behind must not make the
// next run skip anything.
func TestRunIgnoresAStaleControlFile(t *testing.T) {
	isolate(t)
	repo, seen := skipEnvRepo(t)
	chdir(t, repo)
	q, _, info, err := openQueue(".", 0)
	if err != nil {
		t.Fatal(err)
	}
	ref := commitqueue.RunRef{Name: "again", Repo: info.CommonDir}
	if err := q.UpdateControl(ref, func(ctl *commitqueue.RunControl) { ctl.Skip = []string{"Lint"} }); err != nil {
		t.Fatal(err)
	}
	if code := runCommit("again", repo, []string{"-m", "feat: a"}, 0, runOptions{}); code != 0 {
		t.Fatalf("runCommit = %d", code)
	}
	if got := readFile(t, seen); got != "" {
		t.Errorf("hook saw COMMIT_QUEUE_SKIP=%q from a stale control file", got)
	}
}

func TestRunSkipE2ERefusesAnAgent(t *testing.T) {
	state := isolate(t)
	agentShell(t, true)
	repo, _ := skipEnvRepo(t)
	head := git(t, repo, "rev-parse", "HEAD")

	var errOut bytes.Buffer
	if code := dispatch([]string{"run", "--skip-e2e", "agent", repo, "-m", "feat: a"}, &bytes.Buffer{}, &errOut); code != 1 {
		t.Fatalf("run exited %d, want 1", code)
	}
	if !strings.Contains(errOut.String(), "an agent may not skip") {
		t.Errorf("error %q should say why", errOut.String())
	}
	if got := git(t, repo, "rev-parse", "HEAD"); got != head {
		t.Error("the agent's commit was made")
	}
	if _, err := os.Stat(filepath.Join(state, "runs")); err == nil {
		entries, _ := filepath.Glob(filepath.Join(state, "runs", "*", "agent.log"))
		if len(entries) != 0 {
			t.Error("a refused run was queued")
		}
	}
}

func TestUnskipTakesAStepBackOffAWaitingRun(t *testing.T) {
	isolate(t)
	chdir(t, newRepo(t))
	queueTickets(t, "run")
	q, _, repo, err := openQueue(".", 0)
	if err != nil {
		t.Fatal(err)
	}
	ref := commitqueue.RunRef{Name: "run", Repo: repo.CommonDir}
	if err := q.Skip(ref, "Lint", commitqueue.EndToEndStep); err != nil {
		t.Fatal(err)
	}
	if err := q.Unskip(ref, commitqueue.EndToEndStep); err != nil {
		t.Fatal(err)
	}
	ctl, err := q.ReadControl(ref)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(ctl.Skip, ","); got != "Lint" {
		t.Errorf("skip list %q, want Lint", got)
	}
	if err := q.Unskip(commitqueue.RunRef{Name: "missing", Repo: repo.CommonDir}, "Lint"); err == nil {
		t.Error("unskipping a run not in the queue should fail")
	}
}

func TestSkipEnvRoundTrips(t *testing.T) {
	for _, tc := range []struct {
		value string
		want  []string
	}{
		{"", nil},
		{"End-to-end tests", []string{"End-to-end tests"}},
		{"Tests mobile, Lint,,", []string{"Tests mobile", "Lint"}},
	} {
		got := commitqueue.SplitSkip(tc.value)
		if strings.Join(got, "|") != strings.Join(tc.want, "|") {
			t.Errorf("SplitSkip(%q) = %q, want %q", tc.value, got, tc.want)
		}
	}
	if got := commitqueue.JoinSkip([]string{"Lint", "End-to-end tests"}); got != "Lint,End-to-end tests" {
		t.Errorf("JoinSkip = %q", got)
	}
}

// A repo whose pre-commit has no e2e suites (upc-me's lint/typecheck-only
// setup): --skip-e2e changes nothing but the note in the log, and the
// commit goes through as usual.
func TestRunSkipE2EInARepoWithoutE2E(t *testing.T) {
	state := isolate(t)
	agentShell(t, false)
	repo, seen := skipEnvRepo(t)
	writeFile(t, filepath.Join(repo, ".pre-commit.json"), `{ "features": { "lint": true, "typecheck": true }, "ignore": ["e2e/"] }`)

	var errOut bytes.Buffer
	if code := dispatch([]string{"run", "--skip-e2e", "lint-only", repo, "-m", "feat: a"}, &bytes.Buffer{}, &errOut); code != 0 {
		t.Fatalf("run exited %d: %s", code, errOut.String())
	}
	if got := git(t, repo, "log", "-1", "--format=%s"); got != "feat: a" {
		t.Errorf("last commit %q, want the queued one", got)
	}
	if got := readFile(t, seen); got != "End-to-end tests" {
		t.Errorf("hook saw COMMIT_QUEUE_SKIP=%q", got)
	}
	log, _ := runResult(t, state, repo, "lint-only")
	if !strings.Contains(log, "has no e2e suites (features.e2e); there is no e2e to skip") {
		t.Errorf("log should say there is no e2e to skip:\n%s", log)
	}
	if strings.Contains(log, "no e2e pass is recorded") {
		t.Errorf("a repo without e2e records no passes to begin with:\n%s", log)
	}
}
