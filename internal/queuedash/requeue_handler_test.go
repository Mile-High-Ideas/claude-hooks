//go:build !windows

package queuedash

import (
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/milehighideas/claude-hooks/internal/commitqueue"
)

func postAction(t *testing.T, url, body string) int {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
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

func TestDashboardRequeueAndSwapRefusals(t *testing.T) {
	f := newQueueFixture(t)
	owner := exec.Command("sleep", "30")
	if err := owner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = owner.Process.Kill(); _ = owner.Wait() })
	f.hold("held-by-shell", owner.Process.Pid)
	f.wait("waiter")
	history, err := OpenHistory(filepath.Join(t.TempDir(), "history.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(NewDashboard(NewCollector(f.queue, history, f.alive), history, 2, 20).Handler())
	defer srv.Close()
	key := commitqueue.RepoKey(testRepo)
	run := func(name string) string { return `{"repoKey":"` + key + `","name":"` + name + `"}` }

	tests := []struct {
		name string
		path string
		body string
		want int
	}{
		{"requeue a waiter", "/api/runs/requeue", run("waiter"), http.StatusConflict},
		{"requeue a non-runner", "/api/runs/requeue", run("held-by-shell"), http.StatusConflict},
		{"requeue an unknown run", "/api/runs/requeue", run("nope"), http.StatusNotFound},
		{"requeue to position -1", "/api/runs/requeue", `{"repoKey":"` + key + `","name":"held-by-shell","position":-1}`, http.StatusBadRequest},
		{"swap with an unknown waiter", "/api/runs/swap", `{"running":` + run("held-by-shell") + `,"waiting":` + run("nope") + `}`, http.StatusNotFound},
		{"swap without a waiter", "/api/runs/swap", `{"running":` + run("held-by-shell") + `}`, http.StatusBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if status := postAction(t, srv.URL+tt.path, tt.body); status != tt.want {
				t.Errorf("status %d, want %d", status, tt.want)
			}
		})
	}
}

func TestDashboardRefusedSwapLeavesTheLineAlone(t *testing.T) {
	f := newQueueFixture(t)
	owner := exec.Command("sleep", "30")
	if err := owner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = owner.Process.Kill(); _ = owner.Wait() })
	f.hold("held-by-shell", owner.Process.Pid)
	f.wait("first", "second")
	history, err := OpenHistory(filepath.Join(t.TempDir(), "history.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(NewDashboard(NewCollector(f.queue, history, f.alive), history, 2, 20).Handler())
	defer srv.Close()
	key := commitqueue.RepoKey(testRepo)

	body := `{"running":{"repoKey":"` + key + `","name":"held-by-shell"},"waiting":{"repoKey":"` + key + `","name":"second"}}`
	if status := postAction(t, srv.URL+"/api/runs/swap", body); status != http.StatusConflict {
		t.Fatalf("status %d, want 409", status)
	}
	if got := waitingOrder(dashState(t, srv.URL)); got != "first,second" {
		t.Errorf("a refused swap reordered the line to %s", got)
	}
}
