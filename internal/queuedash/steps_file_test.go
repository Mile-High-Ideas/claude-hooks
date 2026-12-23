package queuedash

import (
	"strings"
	"testing"
)

// The hook of this run prints this machine's e2e only after the worker's checks,
// so the log does not have it while it runs.
func TestBuildRunShowsAStepItsLogDoesNotHaveYet(t *testing.T) {
	in := runInput(t)
	in.SlotHeld = true
	in.Where = &Where{Location: LocationRemote, Label: "Tower", MacChecks: []string{"End-to-end tests mobile"}}
	in.Text = strings.Join([]string{
		"[run-commit] queued at 1791992400 pid 4242 on feat/x in /work/app",
		"[commit-slot] issue-1019 holds slot-1 from 15:42:17",
		"  ▶ 15:42:20 Lint",
		"  ✅ Lint (15:42:30, 10s)",
		"  ▶ 15:43:00 End-to-end tests",
		"  ▶ 15:43:00 End-to-end tests portal",
		"",
	}, "\n")
	in.StepsText = strings.Join([]string{
		"  ▶ 15:42:20 Lint",
		"  ▶ 15:42:25 End-to-end tests mobile",
		"",
	}, "\n")

	run := BuildRun(in)
	mobile := findRunStep(t, run, "End-to-end tests mobile")
	if mobile.Result != StepRunning || mobile.Where == nil || mobile.Where.Label != "Local" {
		t.Errorf("mobile = %s on %+v, want running here", mobile.Result, mobile.Where)
	}
	assertI64(t, "StartedAt", mobile.StartedAt, utc(t, "2026-10-14T15:42:25"))
	if got := findRunStep(t, run, "Lint").Result; got != StepPassed {
		t.Errorf("Lint = %s, want what the log says", got)
	}
	for _, name := range PendingSteps(run, []Run{run}) {
		if name == mobile.Name {
			t.Error("it is listed as still to come")
		}
	}

	in.StepsText += "  ✅ End-to-end tests mobile (15:44:25, 2m0s)\n"
	if got := findRunStep(t, BuildRun(in), "End-to-end tests mobile").Result; got != StepPassed {
		t.Errorf("mobile = %s once it is through, want passed", got)
	}

	// The log has it all by the end; a file left behind adds nothing.
	in.Exit = &ExitInfo{Code: 0, MtimeMs: utc(t, "2026-10-14T15:50:00")}
	for _, step := range BuildRun(in).Steps {
		if step.Name == mobile.Name {
			t.Error("a finished run took a step from the steps file")
		}
	}
}
