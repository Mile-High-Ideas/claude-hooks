//go:build !windows

package queuedash

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/milehighideas/claude-hooks/internal/commitqueue"
)

func TestDashboardSkipsAllChecksOfAWaitingRunOnly(t *testing.T) {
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
		{"running", body("holder-1"), http.StatusConflict},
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
