//go:build !windows

package queuedash

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/milehighideas/claude-hooks/internal/commitqueue"
)

const onDemandConfig = `{ "features": { "e2e": true }, "e2eConfig": { "suites": [
  { "name": "portal", "paths": ["apps/portal/"] },
  { "name": "mobile", "label": "iOS", "group": "mobile", "paths": ["apps/mobile/"], "onDemand": true },
  { "name": "mobile-android", "label": "Android", "group": "mobile", "paths": ["apps/mobile/"], "onDemand": true }
] } }`

// onDemandServer serves a dashboard with one run, "one", of a repository with
// two on-demand suites. log is what its log says after the first line.
func onDemandServer(t *testing.T, running bool, log string) (*queueFixture, string) {
	t.Helper()
	f := newQueueFixture(t)
	worktree := t.TempDir()
	writeTestFile(t, filepath.Join(worktree, ".pre-commit.json"), onDemandConfig)
	if running {
		f.hold("one", 7)
	} else {
		f.wait("one")
	}
	f.writeRun("one", fmt.Sprintf("[run-commit] queued at %d pid 7 on main in %s\n%s", time.Now().Unix(), worktree, log), nil)
	history, err := OpenHistory(filepath.Join(t.TempDir(), "history.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(NewDashboard(NewCollector(f.queue, history, f.alive), history, 2, 20).Handler())
	t.Cleanup(srv.Close)
	return f, srv.URL
}

// shownOnDemand is what the page is told of the run's on-demand suites, and of
// the ones asked for.
func shownOnDemand(t *testing.T, url string) string {
	t.Helper()
	_, body := get(t, url+"/api/state", "")
	var state DashboardState
	if err := json.Unmarshal([]byte(body), &state); err != nil {
		t.Fatalf("state: %v\n%s", err, body)
	}
	var suites []OnDemandSuite
	var ask *E2EAsk
	groups := 0
	switch {
	case len(state.Waiting) == 1:
		suites, ask, groups = state.Waiting[0].OnDemand, state.Waiting[0].E2EAsk, len(state.Waiting[0].SuiteGroups)
	case len(state.Running) == 1:
		suites, ask, groups = state.Running[0].OnDemand, state.Running[0].E2EAsk, len(state.Running[0].SuiteGroups)
	default:
		t.Fatalf("no run in %s", body)
	}
	var out []string
	for _, s := range suites {
		text := s.Name + " " + string(s.State)
		if s.TooLate {
			text += " too late"
		}
		out = append(out, text)
	}
	if ask != nil {
		out = append(out, ask.Text)
	}
	if groups > 0 {
		out = append(out, "skip offered")
	}
	return strings.Join(out, ", ")
}

func askBody(suites, extra string) string {
	return `{"repoKey":"` + commitqueue.RepoKey(testRepo) + `","name":"one","suites":[` + suites + `]` + extra + `}`
}

func TestAWaitingRunIsAskedForOnDemandSuites(t *testing.T) {
	f, url := onDemandServer(t, false, "")
	post := func(body string, want int) {
		t.Helper()
		if status := postAction(t, url+"/api/runs/with-e2e", body); status != want {
			t.Errorf("%s: status %d, want %d", body, status, want)
		}
	}
	expect := func(want string) {
		t.Helper()
		if got := shownOnDemand(t, url); got != want {
			t.Errorf("shown %q, want %q", got, want)
		}
	}
	expect("iOS offered, Android offered")
	post(askBody(`"mobile"`, ""), http.StatusNoContent)
	expect("iOS asked, Android offered, iOS e2e asked for")
	post(askBody(`"mobile-android"`, ""), http.StatusNoContent)
	expect("iOS asked, Android asked, mobile e2e asked for")
	post(askBody(`"mobile"`, `,"undo":true`), http.StatusNoContent)
	expect("iOS offered, Android asked, Android e2e asked for")

	post(askBody(`"tablet"`, ""), http.StatusBadRequest)
	post(askBody(``, ""), http.StatusBadRequest)
	post(strings.Replace(askBody(`"mobile"`, ""), `"one"`, `"other"`, 1), http.StatusNotFound)
	if err := f.queue.Skip(commitqueue.RunRef{Name: "one", Repo: testRepo}, commitqueue.EndToEndStep); err != nil {
		t.Fatal(err)
	}
	post(askBody(`"mobile"`, ""), http.StatusConflict)
}

const runningLog = "[commit-slot] one holds slot-1 from 10:00:00\n  ▶ 10:00:01 End-to-end tests\n"

func TestARunningRunTakesARequestUntilItsE2EIsOver(t *testing.T) {
	const closed = "  ℹ End-to-end tests mobile is labelled: End-to-end tests iOS\n" +
		"  ℹ End-to-end tests iOS does not run: it runs only when someone asks for it\n"
	const started = "  ℹ End-to-end tests mobile is labelled: End-to-end tests iOS\n" +
		"  ℹ End-to-end tests iOS runs for: a request\n  ▶ 10:00:02 End-to-end tests iOS\n"
	for _, tc := range []struct {
		name, log string
		status    int
		want      string
	}{
		{"while its e2e runs", "", http.StatusNoContent, "iOS asked, Android offered, iOS e2e asked for, skip offered"},
		{"once it has closed", closed, http.StatusConflict, "iOS closed, Android offered"},
		{"when the suite runs", started, http.StatusConflict, "iOS started, Android offered, iOS e2e asked for, skip offered"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, url := onDemandServer(t, true, runningLog+tc.log)
			if status := postAction(t, url+"/api/runs/with-e2e", askBody(`"mobile"`, "")); status != tc.status {
				t.Errorf("status %d, want %d", status, tc.status)
			}
			if got := shownOnDemand(t, url); got != tc.want {
				t.Errorf("shown %q, want %q", got, tc.want)
			}
		})
	}
}

// A request can arrive just as the run closes. The page must not show it as if
// the suite were still to come.
func TestARequestThatCameTooLateSaysSo(t *testing.T) {
	f, url := onDemandServer(t, true, runningLog+"  ℹ End-to-end tests mobile-android does not run: it runs only when someone asks for it\n")
	if err := f.queue.AskE2E(commitqueue.RunRef{Name: "one", Repo: testRepo}, "mobile-android"); err != nil {
		t.Fatal(err)
	}
	if got, want := shownOnDemand(t, url), "iOS offered, Android closed too late"; got != want {
		t.Errorf("shown %q, want %q", got, want)
	}
}

func TestAPlanHasAnOnDemandSuiteOnlyWhenAskedFor(t *testing.T) {
	worktree := t.TempDir()
	writeTestFile(t, filepath.Join(worktree, ".pre-commit.json"), onDemandConfig)
	staged := stagedFiles{files: []string{"apps/mobile/a.ts"}, known: true}
	for asked, want := range map[string]string{
		"":       "",
		"mobile": "End-to-end tests|End-to-end tests mobile",
		"portal": "End-to-end tests|End-to-end tests portal",
	} {
		plan := ReadStepPlan(worktree, staged, true, commitqueue.SplitSkip(asked))
		if got := strings.Join(plan.steps, "|"); got != want {
			t.Errorf("asked %q: steps %q, want %q", asked, got, want)
		}
		if got := strings.Join(plan.onDemand, " "); got != "mobile mobile-android" {
			t.Errorf("asked %q: on demand %q", asked, got)
		}
	}
}
