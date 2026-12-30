package queuedash

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"
)

type fakeCloud struct{}

func (fakeCloud) View(time.Time) *CloudView {
	return &CloudView{Runs: []CloudRun{{ID: "a"}}}
}

func (fakeCloud) Log(id string) (string, bool) { return "the log", id == "a" }

func TestSessionURL(t *testing.T) {
	tests := map[string]string{
		"cse_01Ab":          "https://claude.ai/code/session_01Ab",
		"session_01Ab":      "https://claude.ai/code/session_01Ab",
		"my-host":           "",
		"cse_1/../../x":     "",
		"javascript:cse_01": "",
	}
	for session, want := range tests {
		if got := SessionURL(session); got != want {
			t.Errorf("SessionURL(%q) = %q, want %q", session, got, want)
		}
	}
}

func TestInCloud(t *testing.T) {
	local := StepWhere{Location: LocationLocal, Label: LocalLabel}
	view := RunningView{
		Run:     Run{Where: AssumedLocal(), ReportDir: qdStr("/r"), Worktree: qdStr("/w")},
		Steps:   []LiveStep{{RunStep: RunStep{Name: "Tests", Where: &local}}},
		Pending: []PendingStep{{Name: "Typecheck", Where: &local}},
	}
	got := InCloud(view, "cse_1")
	if got.Where.Label != CloudLabel || got.Where.Runner != "cse_1" || !got.Where.IsRemote() {
		t.Errorf("where = %+v", got.Where)
	}
	if got.ReportDir != nil || got.Worktree != nil || got.Steps[0].Where != nil || got.Pending[0].Where != nil {
		t.Errorf("it still has the session's paths or places: %+v", got)
	}
	if view.Steps[0].Where == nil {
		t.Error("it changed the view it was given")
	}
}

func TestRunningViewAsOf(t *testing.T) {
	view := RunningView{
		Run: Run{State: StateRunning, SlotAcquiredAt: qdI64(100)},
		Steps: []LiveStep{
			{RunStep: RunStep{Result: StepRunning, StartedAt: qdI64(300)}},
			{RunStep: RunStep{Result: StepPassed, StartedAt: qdI64(100)}, ElapsedMs: qdI64(5)},
		},
	}
	got := view.AsOf(1000)
	if *got.ElapsedMs != 900 || *got.Steps[0].ElapsedMs != 700 || *got.Steps[1].ElapsedMs != 5 {
		t.Errorf("elapsed %d, steps %d and %d", *got.ElapsedMs, *got.Steps[0].ElapsedMs, *got.Steps[1].ElapsedMs)
	}
	if view.Steps[0].ElapsedMs != nil {
		t.Error("it changed the view it was given")
	}
	view.State = StateFinished
	if view.AsOf(1000).ElapsedMs != nil {
		t.Error("a finished run got an elapsed time")
	}
}

func TestCloudLogHandler(t *testing.T) {
	get := func(d *Dashboard, id string) (int, string) {
		rec := httptest.NewRecorder()
		d.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/api/cloud/log?id="+id, nil))
		return rec.Code, rec.Body.String()
	}
	d := &Dashboard{}
	if code, _ := get(d, "a"); code != 404 {
		t.Errorf("without an inbox: %d", code)
	}
	d.SetCloud(fakeCloud{})
	if code, body := get(d, "a"); code != 200 || body != "the log" {
		t.Errorf("got %d %q", code, body)
	}
	if code, _ := get(d, "b"); code != 404 {
		t.Errorf("unknown run: %d", code)
	}
}

func TestStateLeavesOutCloudWithoutAnInbox(t *testing.T) {
	data, err := json.Marshal(DashboardState{})
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	if _, ok := fields["cloud"]; ok {
		t.Error("the state has a cloud field")
	}
}
