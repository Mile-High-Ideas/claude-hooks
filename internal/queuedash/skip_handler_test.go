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

func TestDashboardSkipsAndUnskipsE2EOfAWaitingRun(t *testing.T) {
	f := newQueueFixture(t)
	f.wait("waiter")
	history, err := OpenHistory(filepath.Join(t.TempDir(), "history.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(NewDashboard(NewCollector(f.queue, history, f.alive), history, 2, 20).Handler())
	defer srv.Close()
	key := commitqueue.RepoKey(testRepo)
	body := func(name, extra string) string {
		return `{"repoKey":"` + key + `","name":"` + name + `","step":"End-to-end tests"` + extra + `}`
	}
	skipList := func() string {
		ctl, err := f.queue.ReadControl(commitqueue.RunRef{Name: "waiter", Repo: testRepo})
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(ctl.Skip, ",")
	}

	if status := postAction(t, srv.URL+"/api/runs/skip", body("waiter", "")); status != http.StatusNoContent {
		t.Fatalf("skip: status %d", status)
	}
	if got := skipList(); got != "End-to-end tests" {
		t.Errorf("after skip: %q", got)
	}
	if status := postAction(t, srv.URL+"/api/runs/skip", body("waiter", `,"undo":true`)); status != http.StatusNoContent {
		t.Fatalf("undo: status %d", status)
	}
	if got := skipList(); got != "" {
		t.Errorf("after undo: %q", got)
	}
	if status := postAction(t, srv.URL+"/api/runs/skip", body("nope", `,"undo":true`)); status != http.StatusNotFound {
		t.Errorf("undo for an unknown run: status %d, want 404", status)
	}
}
