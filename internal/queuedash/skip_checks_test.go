//go:build !windows

package queuedash

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/milehighideas/claude-hooks/internal/commitqueue"
)

func TestDashboardSkipAllChecksRefusals(t *testing.T) {
	f := newQueueFixture(t)
	f.hold("holder-1", 101)
	f.hold("holder-2", 102)
	f.wait("old-runner")
	history, err := OpenHistory(filepath.Join(t.TempDir(), "history.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(NewDashboard(NewCollector(f.queue, history, f.alive), history, 2, 20).Handler())
	defer srv.Close()
	url := srv.URL + "/api/runs/skip-checks"
	body := func(name string) string {
		return `{"repoKey":"` + commitqueue.RepoKey(testRepo) + `","name":"` + name + `"}`
	}
	for _, tt := range []struct {
		name, body string
		want       int
	}{
		{"a slot held with acquire", body("holder-1"), http.StatusConflict},
		{"queued by an older commit-queue", body("old-runner"), http.StatusConflict},
		{"unknown", body("nope"), http.StatusNotFound},
		{"no name", body(""), http.StatusBadRequest},
	} {
		if got := postAction(t, url, tt.body); got != tt.want {
			t.Errorf("%s: status %d, want %d", tt.name, got, tt.want)
		}
	}
	// A page on another site must not reach it.
	req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(body("old-runner")))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://example.com")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("cross-origin: status %d, want 403", resp.StatusCode)
	}
}

// A running run that was let through: the step that failed stays visible, and
// the run is a success that did run somewhere.
func TestRunLetThroughKeepsItsFailedStep(t *testing.T) {
	run := BuildRun(RunInput{
		Name: "issue-2",
		Text: "[run-commit] queued at 1766420000 pid 7 on main in /code/app\n" +
			"[commit-slot] issue-2 holds slot-1 from 09:13:21\n" +
			"  ▶ 09:13:22 Lint\n" +
			"  ❌ Lint (09:13:24, 2.0s, 3 errors)\n" +
			"   ⏩ Tests skipped on request (commit-queue skip)\n" +
			"   ⏩ all remaining checks skipped on request (commit-queue skip --all)\n" +
			"[main 07cf8f7] feat: a\n",
		LogMtimeMs: 1766420005000,
		NowMs:      1766420006000,
		Exit:       &ExitInfo{Code: 0, MtimeMs: 1766420005000},
	})
	if !run.ChecksSkipped || run.Failure != nil || run.Where == nil {
		t.Errorf("run = %+v, want a success marked as skipped that ran here", run)
	}
	if len(run.SkippedOnRequest) != 1 || run.SkippedOnRequest[0] != "Tests" {
		t.Errorf("skipped steps %v, want Tests only", run.SkippedOnRequest)
	}
	failed := false
	for _, step := range run.Steps {
		failed = failed || (step.Name == "Lint" && step.Result == StepFailed)
	}
	if !failed {
		t.Errorf("the failed step is gone: %+v", run.Steps)
	}
}

func TestRunCommittedWithoutChecksIsASuccessThatRanNowhere(t *testing.T) {
	run := BuildRun(RunInput{
		Name: "issue-1",
		Text: "[run-commit] queued at 1766420000 pid 7 on main in /code/app\n" +
			"[commit-queue] issue-1 waiting, position 1 of the line\n" +
			"[run-commit] all checks skipped on request: committing with --no-verify\n" +
			"[main 07cf8f7] feat: a\n",
		LogMtimeMs: 1766420005000,
		NowMs:      1766420006000,
		Exit:       &ExitInfo{Code: 0, MtimeMs: 1766420005000},
	})
	if run.State != StateFinished || *run.ExitCode != 0 || run.Failure != nil || !run.ChecksSkipped {
		t.Errorf("run = %+v, want a finished success marked as skipped", run)
	}
	if run.Where != nil || len(run.Steps) != 0 || run.SlotAcquiredAt != nil {
		t.Errorf("where %v, steps %v, slot %v: no check ran anywhere", run.Where, run.Steps, run.SlotAcquiredAt)
	}
}

func TestDashboardShowsAndResumesARunOnHold(t *testing.T) {
	f := newQueueFixture(t)
	history, err := OpenHistory(filepath.Join(t.TempDir(), "history.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(NewDashboard(NewCollector(f.queue, history, f.alive), history, 2, 20).Handler())
	defer srv.Close()
	waiting, served := make(chan struct{}), make(chan error, 1)
	go func() {
		_, err := f.queue.Acquire(context.Background(), commitqueue.Caller{Name: "held", Repo: testRepo, Hold: true}, func(int) { close(waiting) }, nil)
		served <- err
	}()
	<-waiting
	if state := dashState(t, srv.URL); len(state.Waiting) != 1 || state.Waiting[0].HeldAt == 0 {
		t.Errorf("waiting = %+v, want the run on hold", state.Waiting)
	}
	body := `{"repoKey":"` + commitqueue.RepoKey(testRepo) + `","name":"held","resume":true}`
	if got := postAction(t, srv.URL+"/api/runs/pause", body); got != http.StatusNoContent {
		t.Fatalf("resume: status %d", got)
	}
	if err := <-served; err != nil {
		t.Errorf("after resume: %v", err)
	}
}
