package queuedash

// ResolveWhere settles where a run's checks ran. A run that has started
// (running, abandoned or finished) with no where file is assumed to have
// run here (AssumedLocal), so the dashboard, history and status agree. A
// run still waiting keeps only what was recorded, which is where a requeued
// run ran last time: one that has not started has run nowhere yet, and one
// committed from the line without its checks never does. Each
// stamped step then gets its own location; derived steps (setup, finish)
// get none.
func ResolveWhere(run Run) Run {
	if run.State != StateWaiting && (!run.ChecksSkipped || run.SlotAcquiredAt != nil) {
		run.Where = EffectiveWhere(run.Where)
	}
	run.Steps = stepsWithWhere(run.Steps, run.Where)
	return run
}

// stepsWithWhere returns a copy of steps with each stamped step's location
// under where; with no where, the copy carries none.
func stepsWithWhere(steps []RunStep, where *Where) []RunStep {
	if steps == nil {
		return nil
	}
	out := make([]RunStep, len(steps))
	for i, step := range steps {
		step.Where = pendingWhere(where, step.Name)
		if step.Derived {
			step.Where = nil
		}
		out[i] = step
	}
	return out
}

// pendingWhere is where the check named step runs under where, or nil when
// the run has no where.
func pendingWhere(where *Where, step string) *StepWhere {
	if where == nil {
		return nil
	}
	loc := where.StepLocation(step)
	return &loc
}
