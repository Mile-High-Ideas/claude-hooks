package commitqueue

import (
	"errors"
	"slices"
)

// WithE2EEnv names the variable a runner sets, when its commit starts, to the
// e2e suites the run was asked to run (RunControl.WithE2E), comma-separated. A
// hook that runs checks on another machine forwards it there, as SkipEnv.
const WithE2EEnv = "COMMIT_QUEUE_WITH_E2E"

// ErrE2ESkipped: a suite was asked for on a run whose e2e, or every check, is
// to be skipped. The skip would win.
var ErrE2ESkipped = errors.New("commitqueue: this run's end-to-end tests are to be skipped; take that back first")

// AskE2E asks a queued run to run these e2e suites, whatever its commit
// changed. A skip of one of them is taken back.
func (q *Queue) AskE2E(ref RunRef, suites ...string) error {
	if _, err := q.stopTarget(ref.Name, ref.Repo); err != nil {
		return err
	}
	return q.withLock(func() error {
		ctl, err := q.ReadControl(ref)
		if err != nil {
			return err
		}
		if ctl.SkipChecks || slices.Contains(ctl.Skip, EndToEndStep) {
			return ErrE2ESkipped
		}
		return q.updateControlLocked(ref, func(ctl *RunControl) {
			for _, suite := range suites {
				if suite != "" && !slices.Contains(ctl.WithE2E, suite) {
					ctl.WithE2E = append(ctl.WithE2E, suite)
				}
				ctl.Skip = slices.DeleteFunc(ctl.Skip, func(step string) bool {
					return step == EndToEndStep+" "+suite
				})
			}
		})
	})
}

// UnaskE2E takes that back, for a suite the run has not reached.
func (q *Queue) UnaskE2E(ref RunRef, suites ...string) error {
	if _, err := q.stopTarget(ref.Name, ref.Repo); err != nil {
		return err
	}
	return q.UpdateControl(ref, func(ctl *RunControl) {
		ctl.WithE2E = slices.DeleteFunc(ctl.WithE2E, func(name string) bool { return slices.Contains(suites, name) })
	})
}
