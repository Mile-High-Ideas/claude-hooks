//go:build !windows

package queuedash

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/milehighideas/claude-hooks/internal/commitqueue"
	"github.com/milehighideas/claude-hooks/internal/workerpool"
)

var testTargets = []workerpool.Target{
	{Value: "", Label: "Auto"},
	{Value: "local", Label: "M4"},
	{Value: "tower-ci", Label: "Tower"},
	{Value: "m1-ci", Label: "M1"},
}

func targetServer(t *testing.T, f *queueFixture, targets []workerpool.Target) (*httptest.Server, *Dashboard) {
	t.Helper()
	history, err := OpenHistory(filepath.Join(t.TempDir(), "history.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	dash := NewDashboard(NewCollector(f.queue, history, f.alive), history, 2, 20)
	if targets != nil {
		dash.SetTargets(func() []workerpool.Target { return targets })
	}
	srv := httptest.NewServer(dash.Handler())
	t.Cleanup(srv.Close)
	return srv, dash
}

func TestDashboardSetsAWaitingRunsTarget(t *testing.T) {
	f := newQueueFixture(t)
	f.wait("waiter")
	srv, _ := targetServer(t, f, testTargets)
	key := commitqueue.RepoKey(testRepo)
	body := func(name, target string) string {
		return `{"repoKey":"` + key + `","name":"` + name + `","target":"` + target + `"}`
	}
	target := func() string {
		ctl, err := f.queue.ReadControl(commitqueue.RunRef{Name: "waiter", Repo: testRepo})
		if err != nil {
			t.Fatal(err)
		}
		return ctl.Target
	}

	if status := postAction(t, srv.URL+"/api/runs/target", body("waiter", "m1-ci")); status != http.StatusNoContent {
		t.Fatalf("set m1-ci: status %d", status)
	}
	if got := target(); got != "m1-ci" {
		t.Errorf("target = %q, want m1-ci", got)
	}
	if status := postAction(t, srv.URL+"/api/runs/target", body("waiter", "")); status != http.StatusNoContent {
		t.Fatalf("set auto: status %d", status)
	}
	if got := target(); got != "" {
		t.Errorf("target after Auto = %q, want none", got)
	}
	if status := postAction(t, srv.URL+"/api/runs/target", body("waiter", "pi")); status != http.StatusBadRequest {
		t.Errorf("unknown target: status %d, want 400", status)
	}
	if status := postAction(t, srv.URL+"/api/runs/target", body("nope", "local")); status != http.StatusNotFound {
		t.Errorf("unknown run: status %d, want 404", status)
	}
}

func TestDashboardRefusesATargetForARunningRun(t *testing.T) {
	f := newQueueFixture(t)
	f.hold("runner", 100)
	srv, _ := targetServer(t, f, testTargets)
	body := `{"repoKey":"` + commitqueue.RepoKey(testRepo) + `","name":"runner","target":"local"}`
	if status := postAction(t, srv.URL+"/api/runs/target", body); status != http.StatusConflict {
		t.Errorf("running run: status %d, want 409", status)
	}
}

func TestDashboardStateListsTargetsAndAWaitersTarget(t *testing.T) {
	f := newQueueFixture(t)
	f.wait("waiter")
	f.writeRun("waiter", "[run-commit] queued at 1796000000 pid 42 on main in /code/app\n", nil)
	if err := f.queue.SetTarget(commitqueue.RunRef{Name: "waiter", Repo: testRepo}, "tower-ci"); err != nil {
		t.Fatal(err)
	}
	_, dash := targetServer(t, f, testTargets)
	dash.now = func() time.Time { return time.Unix(1_796_000_100, 0) }
	state, _, err := dash.State(20)
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Targets) != 4 || state.Targets[1].Label != "M4" {
		t.Errorf("targets = %+v", state.Targets)
	}
	if len(state.Waiting) != 1 || state.Waiting[0].Target != "tower-ci" {
		t.Errorf("waiting = %+v, want waiter pinned to tower-ci", state.Waiting)
	}
}

func TestDashboardWithoutTargetsSendsAnEmptyList(t *testing.T) {
	f := newQueueFixture(t)
	_, dash := targetServer(t, f, nil)
	state, _, err := dash.State(20)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(state)
	var decoded map[string]any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if list, ok := decoded["targets"].([]any); !ok || len(list) != 0 {
		t.Errorf("targets = %v, want []", decoded["targets"])
	}
}
