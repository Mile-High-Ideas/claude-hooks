package queuedash

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// openStepsInput is a run whose log never says how "Tests web" and "Build
// check" ended.
func openStepsInput(t *testing.T) RunInput {
	t.Helper()
	in := runInput(t)
	in.SlotHeld = true
	in.Text = strings.Join([]string{
		"[run-commit] queued at 1791992400 pid 4242 on feat/x in /work/app",
		"[commit-slot] issue-1019 holds slot-1 from 15:42:17",
		"  ▶ 15:42:20 Tests",
		"  ▶ 15:42:20 Tests web",
		"  ▶ 15:42:20 Build check",
		"  ▶ 15:42:20 Lint",
		"  ✅ Lint (15:42:30, 10s)",
		"  ✅ Tests (15:43:20, 1m0s)",
		"",
	}, "\n")
	return in
}

func TestBuildRunEndsAnOpenStepWithItsGroup(t *testing.T) {
	run := BuildRun(openStepsInput(t))

	web := findRunStep(t, run, "Tests web")
	if web.Result != StepEnded {
		t.Errorf("Tests web = %s, want ended with its group", web.Result)
	}
	assertI64(t, "Tests web EndedAt", web.EndedAt, utc(t, "2026-10-14T15:43:20"))
	assertNilI64(t, "Tests web DurationMs", web.DurationMs)

	// Checks run at the same time: one that ended says nothing of the others.
	if got := findRunStep(t, run, "Build check").Result; got != StepRunning {
		t.Errorf("Build check = %s, want still running", got)
	}
}

func TestBuildRunLeavesNoStepRunningAfterTheRun(t *testing.T) {
	finished := openStepsInput(t)
	finished.Exit = &ExitInfo{Code: 1, MtimeMs: utc(t, "2026-10-14T15:44:00")}
	abandoned := openStepsInput(t)
	abandoned.IsRunnerAlive = func(int) bool { return false }
	abandoned.LogMtimeMs = utc(t, "2026-10-14T15:43:21")
	noChecks := abandoned
	noChecks.Text = strings.SplitN(abandoned.Text, "  ▶", 2)[0]

	cases := []struct {
		name    string
		in      RunInput
		state   RunState
		step    string
		endedAt string
	}{
		{"finished", finished, StateFinished, "Build check", "2026-10-14T15:44:00"},
		{"abandoned", abandoned, StateAbandoned, "Build check", "2026-10-14T15:43:21"},
		{"abandoned during setup", noChecks, StateAbandoned, SetupStep, "2026-10-14T15:43:21"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			run := BuildRun(tc.in)
			if run.State != tc.state {
				t.Fatalf("State = %s, want %s", run.State, tc.state)
			}
			if anyResult(run.Steps, StepRunning) {
				t.Errorf("a step is still running: %+v", run.Steps)
			}
			step := findRunStep(t, run, tc.step)
			if step.Result != StepEnded {
				t.Errorf("%s = %s, want ended", tc.step, step.Result)
			}
			assertI64(t, "EndedAt", step.EndedAt, utc(t, tc.endedAt))
			assertNilI64(t, "DurationMs", step.DurationMs)
		})
	}
}

// A run stored before its open steps were ended, whose log is gone, reads
// the same as one built now.
func TestOpenHistoryEndsStoredOpenSteps(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.jsonl")
	line := `{"id":"a@1","state":"finished","finishedAt":5000,"steps":[{"name":"Convex check","startedAt":1000,"endedAt":null,"durationMs":null,"result":"running"}]}`
	if err := os.WriteFile(path, []byte(line+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	history, err := OpenHistory(path)
	if err != nil {
		t.Fatal(err)
	}
	run, ok := history.Get("a@1")
	if !ok {
		t.Fatal("the stored run is missing")
	}
	step := findRunStep(t, run, "Convex check")
	if step.Result != StepEnded {
		t.Errorf("Result = %s, want ended", step.Result)
	}
	assertI64(t, "EndedAt", step.EndedAt, 5000)
}
