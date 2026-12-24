//go:build !windows

package queuedash

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

func TestDashboardSkipsAndUnskipsAGroupOfSuites(t *testing.T) {
	f := newQueueFixture(t)
	worktree := t.TempDir()
	config := `{ "features": { "e2e": true }, "e2eConfig": { "suites": [
  { "name": "portal", "paths": ["apps/portal/"] },
  { "name": "mobile", "label": "iOS", "group": "mobile", "paths": ["apps/mobile/"] },
  { "name": "mobile-android", "label": "Android", "group": "mobile", "paths": ["apps/mobile/"] }
] } }`
	writeTestFile(t, filepath.Join(worktree, ".pre-commit.json"), config)
	f.wait("waiter")
	f.writeRun("waiter", fmt.Sprintf("[run-commit] queued at %d pid 7 on main in %s\n", time.Now().Unix(), worktree), nil)
	history, err := OpenHistory(filepath.Join(t.TempDir(), "history.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	collector := NewCollector(f.queue, history, f.alive)
	srv := httptest.NewServer(NewDashboard(collector, history, 2, 20).Handler())
	defer srv.Close()
	key := commitqueue.RepoKey(testRepo)
	shown := func() string {
		t.Helper()
		_, body := get(t, srv.URL+"/api/state", "")
		var state DashboardState
		if err := json.Unmarshal([]byte(body), &state); err != nil || len(state.Waiting) != 1 {
			t.Fatalf("state: %v\n%s", err, body)
		}
		text := ""
		if skip := state.Waiting[0].E2ESkip; skip != nil {
			text = skip.Text
		}
		for _, action := range state.Waiting[0].SuiteGroups {
			text += fmt.Sprintf(" | %s %s undo=%v", action.Group, strings.Join(action.Names, "+"), action.Undo)
		}
		return text
	}
	post := func(rest string, want int) {
		t.Helper()
		if status := postAction(t, srv.URL+"/api/runs/skip", `{"repoKey":"`+key+`","name":"waiter",`+rest+`}`); status != want {
			t.Errorf("%s: status %d, want %d", rest, status, want)
		}
	}
	const steps = `"steps":["End-to-end tests mobile","End-to-end tests mobile-android"]`

	if got, want := shown(), " | mobile iOS+Android undo=false"; got != want {
		t.Errorf("before: %q, want %q", got, want)
	}
	post(steps, http.StatusNoContent)
	if got, want := shown(), "mobile e2e skipped | mobile iOS+Android undo=true"; got != want {
		t.Errorf("after the skip: %q, want %q", got, want)
	}
	if skip, _ := collector.E2ERequestsOf(key, "waiter", false, time.Now()); skip == nil || skip.Text != "mobile e2e skipped" {
		t.Errorf("commit-queue status would say %+v", skip)
	}
	post(steps+`,"undo":true`, http.StatusNoContent)
	if got, want := shown(), " | mobile iOS+Android undo=false"; got != want {
		t.Errorf("after the undo: %q, want %q", got, want)
	}
	post(`"steps":[]`, http.StatusBadRequest)
	post(`"steps":["End-to-end tests mobile",""]`, http.StatusBadRequest)
}

func writeTestFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}
