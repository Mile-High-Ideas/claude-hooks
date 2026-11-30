//go:build !windows

package queuedash

import (
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/milehighideas/claude-hooks/internal/commitqueue"
)

func postStop(t *testing.T, base, body string) int {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, base+"/api/runs/stop", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

func TestDashboardStopRefusals(t *testing.T) {
	f := newQueueFixture(t)
	// The slot's owner is alive but is not a commit-queue runner, like the
	// shell behind `commit-queue acquire`: it must never be signalled.
	owner := exec.Command("sleep", "30")
	if err := owner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = owner.Process.Kill(); _ = owner.Wait() })
	f.hold("held-by-shell", owner.Process.Pid)
	history, err := OpenHistory(filepath.Join(t.TempDir(), "history.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(NewDashboard(NewCollector(f.queue, history, f.alive), history, 2, 20).Handler())
	defer srv.Close()
	key := commitqueue.RepoKey(testRepo)

	tests := []struct {
		name string
		body string
		want int
	}{
		{"not a runner", `{"repoKey":"` + key + `","name":"held-by-shell"}`, http.StatusConflict},
		{"unknown run", `{"repoKey":"` + key + `","name":"nope"}`, http.StatusNotFound},
		{"other repo", `{"repoKey":"other-00000000","name":"held-by-shell"}`, http.StatusNotFound},
		{"no name", `{"repoKey":"` + key + `"}`, http.StatusBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if status := postStop(t, srv.URL, tt.body); status != tt.want {
				t.Errorf("status %d, want %d", status, tt.want)
			}
		})
	}
	if syscall.Kill(owner.Process.Pid, 0) != nil {
		t.Error("the non-runner owner was signalled")
	}
}
