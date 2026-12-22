package queuedash

import "strings"

// noFinishLine is the note on a step that ended without its log saying how.
const noFinishLine = "the log has no result for this step"

// endStepsOfEndedGroups ends every open step whose group has ended: "Tests"
// ends only after "Tests web" has. Any other step that ended says nothing of
// an open one, because the checks run at the same time.
func endStepsOfEndedGroups(steps []RunStep) []RunStep {
	return endOpenSteps(steps, func(open RunStep) *int64 {
		for _, group := range steps {
			if group.EndedAt != nil && strings.HasPrefix(open.Name, group.Name+" ") {
				return group.EndedAt
			}
		}
		return nil
	})
}

// endStepsOfEndedRun ends every open step of a run that is over at endedAt.
// A nil endedAt is a run still going, which keeps its steps as they are.
func endStepsOfEndedRun(steps []RunStep, endedAt *int64) []RunStep {
	return endOpenSteps(steps, func(RunStep) *int64 { return endedAt })
}

// endOpenSteps marks as ended each running step endOf returns an instant for.
// How long it took stays unknown, so it never counts towards typical times.
func endOpenSteps(steps []RunStep, endOf func(open RunStep) *int64) []RunStep {
	out := make([]RunStep, len(steps))
	for i, step := range steps {
		if step.Result == StepRunning {
			if endedAt := endOf(step); endedAt != nil {
				step.EndedAt = int64Ptr(*endedAt)
				step.Result = StepEnded
				step.Note = stringPtr(noFinishLine)
			}
		}
		out[i] = step
	}
	return out
}

// runEndedAt is when a run that is over ended: at its exit file, or for an
// abandoned run at the last thing its log heard. It is nil for a run that is
// waiting or running.
func runEndedAt(state RunState, finishedAt *int64, logMtimeMs int64) *int64 {
	switch state {
	case StateFinished:
		return finishedAt
	case StateAbandoned:
		return int64Ptr(logMtimeMs)
	default:
		return nil
	}
}
