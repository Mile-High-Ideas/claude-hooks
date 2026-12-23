package queuedash

import "testing"

// A suite that waits for a slot has not started: it stays among the steps to
// come, with who it waits for, until it does.
func TestAStepToComeSaysWhichSlotsItWaitsFor(t *testing.T) {
	const mobile = "End-to-end tests mobile"
	in := runInput(t)
	in.SlotHeld = true
	in.Text = "[run-commit] queued at 1791992400 pid 4242 on feat/x in /work/app\n" +
		"[commit-slot] issue-1019 holds slot-1 from 15:42:17\n" +
		"  ▶ 15:43:00 End-to-end tests\n"
	in.StepsText = "  ℹ " + mobile + " is labelled: iOS\n" +
		"  ⏳ iOS waits for an e2e slot, held by sr-245 (portal)\n" +
		"  ⏳ iOS waits for an e2e slot, held by crm-reach (web)\n"
	view := runningView(BuildRun(in), utc(t, "2026-10-14T15:44:00"), nil, &typicalCache{byMode: map[TestMode]map[string]*float64{}})
	if len(view.Pending) != 1 || view.Pending[0].Name != mobile || view.Pending[0].SlotHolders != "crm-reach (web)" {
		t.Errorf("to come: %+v, want %s waiting for crm-reach (web)", view.Pending, mobile)
	}

	in.StepsText += "  ▶ 15:44:30 iOS\n"
	view = runningView(BuildRun(in), utc(t, "2026-10-14T15:45:00"), nil, &typicalCache{byMode: map[TestMode]map[string]*float64{}})
	if len(view.Pending) != 0 {
		t.Errorf("to come: %+v once it started, want nothing", view.Pending)
	}
}
