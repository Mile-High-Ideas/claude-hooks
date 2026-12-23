package commitqueue

import (
	"errors"
	"fmt"
	"strings"
)

// Where a run's checks are asked to run, in RunControl.Target and TargetEnv.
const (
	// TargetAuto lets the hook choose, as it does with no request. It is
	// stored as no target.
	TargetAuto = "auto"
	// TargetLocal keeps every check on this machine.
	TargetLocal = "local"
)

// TargetEnv names the variable a runner sets, when its commit starts, to the
// target someone picked for the run: TargetLocal, or a remote worker's name.
// It is unset when the hook should choose.
const TargetEnv = "COMMIT_QUEUE_TARGET"

// ErrAlreadyStarted: a target was asked of a run that holds a slot, whose
// checks have already gone where its hook sent them.
var ErrAlreadyStarted = errors.New("commitqueue: the run has started; a target applies to a waiting run")

// SetTarget asks a waiting run to run its checks at target: TargetLocal, a
// worker's name, or TargetAuto (or "") to leave the choice to its hook.
// The hook reads it when the commit starts, so a running run is refused.
func (q *Queue) SetTarget(ref RunRef, target string) error {
	found, err := q.stopTarget(ref.Name, ref.Repo)
	if err != nil {
		return err
	}
	if found.Held {
		return fmt.Errorf("%w: %s", ErrAlreadyStarted, ref.Name)
	}
	return q.SetControlTarget(ref, target)
}

// SetControlTarget records target in ref's control file, whether or not it is
// queued: a runner does so for its own run before it queues it.
func (q *Queue) SetControlTarget(ref RunRef, target string) error {
	target = strings.TrimSpace(target)
	if strings.ContainsAny(target, ",\n\t ") {
		return fmt.Errorf("commitqueue: target %q is not a worker name", target)
	}
	if target == TargetAuto {
		target = ""
	}
	at := q.now().UnixMilli()
	return q.UpdateControl(ref, func(ctl *RunControl) {
		ctl.Target, ctl.TargetBy, ctl.TargetAt = target, q.source, at
	})
}
