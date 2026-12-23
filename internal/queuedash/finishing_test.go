package queuedash

import "testing"

// A step that writes files runs to its end whatever is skipped, and the page
// must say so rather than leave it looking like a skip that did not work.
func TestAStepThatWritesFilesIsFinishingOnceSkipped(t *testing.T) {
	skipAll := func(r *Run) { r.SkipChecksAsked = true }
	skipStep := func(name string) func(*Run) {
		return func(r *Run) { r.SkipRequested = []string{name} }
	}
	tests := []struct {
		name   string
		step   string
		result StepResult
		ask    func(*Run)
		want   bool
	}{
		{"all checks skipped", "Convex validation", StepRunning, skipAll, true},
		{"a formatter, all checks skipped", "Formatting", StepRunning, skipAll, true},
		{"the step itself skipped", "Convex validation", StepRunning, skipStep("Convex validation"), true},
		{"another step skipped", "Convex validation", StepRunning, skipStep("Tests"), false},
		{"nothing skipped", "Convex validation", StepRunning, func(*Run) {}, false},
		{"already done", "Convex validation", StepPassed, skipAll, false},
		{"a step that only reads", "Lint", StepRunning, skipAll, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			run := stateRun("now", StateRunning, tt.ask, []stateStep{{name: tt.step, result: tt.result, start: qdI64(1)}})
			view := runningView(run, stateNowMs, nil, &typicalCache{byMode: map[TestMode]map[string]*float64{}})
			if len(view.Steps) != 1 || view.Steps[0].Finishing != tt.want {
				t.Errorf("Steps = %+v, want one with Finishing = %v", view.Steps, tt.want)
			}
		})
	}
}
