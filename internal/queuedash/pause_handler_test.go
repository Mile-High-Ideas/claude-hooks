//go:build !windows

package queuedash

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/milehighideas/claude-hooks/internal/commitqueue"
)

func TestDashboardPausesAndResumesARunningRun(t *testing.T) {
	f := newQueueFixture(t)
	f.hold("runner", os.Getpid())
	f.wait("waiter")
	history, err := OpenHistory(filepath.Join(t.TempDir(), "history.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(NewDashboard(NewCollector(f.queue, history, f.alive), history, 2, 20).Handler())
	defer srv.Close()
	key := commitqueue.RepoKey(testRepo)
	body := func(name, extra string) string {
		return `{"repoKey":"` + key + `","name":"` + name + `"` + extra + `}`
	}
	paused := func() bool {
		ctl, err := f.queue.ReadControl(commitqueue.RunRef{Name: "runner", Repo: testRepo})
		if err != nil {
			t.Fatal(err)
		}
		return ctl.Paused()
	}

	if status := postAction(t, srv.URL+"/api/runs/pause", body("runner", "")); status != http.StatusNoContent {
		t.Fatalf("pause: status %d", status)
	}
	if !paused() {
		t.Error("not paused after pause")
	}
	if status := postAction(t, srv.URL+"/api/runs/pause", body("runner", `,"resume":true`)); status != http.StatusNoContent {
		t.Fatalf("resume: status %d", status)
	}
	if paused() {
		t.Error("still paused after resume")
	}
	if status := postAction(t, srv.URL+"/api/runs/pause", body("waiter", "")); status != http.StatusConflict {
		t.Errorf("pausing a waiting run: status %d, want 409", status)
	}
	if status := postAction(t, srv.URL+"/api/runs/pause", body("nope", "")); status != http.StatusNotFound {
		t.Errorf("pausing an unknown run: status %d, want 404", status)
	}
	if status := postAction(t, srv.URL+"/api/runs/pause", `{"name":"runner"}`); status != http.StatusBadRequest {
		t.Errorf("a body without repoKey: status %d, want 400", status)
	}
}
