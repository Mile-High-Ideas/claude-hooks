package queuedash

import "testing"

// The checks that ended with the connection are not why the run failed.
func TestALostWorkerIsTheRunsFailure(t *testing.T) {
	log := ParseLog("[run-commit] queued at 1797987446 pid 1 on main in /repo\n" +
		"  ▶ 10:00:00 End-to-end tests mobile\n" +
		"  ❌ End-to-end tests mobile (10:00:05, 5.0s)\n" +
		"[commit-slot] a released slot-0\n" +
		"[run-commit] lost connection to Tower; nothing was committed, so queue the commit again\n")
	code := 1
	if got := failureOf(log, &code); got == nil || *got != "lost connection to Tower" {
		t.Errorf("failure = %v, want lost connection to Tower", got)
	}
}
