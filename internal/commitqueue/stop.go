package commitqueue

import (
	"errors"
	"fmt"
)

// Errors Stop returns when it refuses.
var (
	// ErrNotQueued: the name neither holds a slot nor waits in this repo.
	ErrNotQueued = errors.New("commitqueue: no such run in the queue")
	// ErrNotARunner: the slot's owner is not a commit-queue process, such as
	// the shell behind `commit-queue acquire`; it is never signalled.
	ErrNotARunner = errors.New("commitqueue: the owner is not a commit-queue runner; use commit-queue release")
)

// Stopped says what Stop signalled.
type Stopped struct {
	// Held is true for a run holding a slot, false for one still waiting.
	Held bool
	Slot int
	PID  int
	// OnHold is true when a requeue puts the run back in line on hold.
	OnHold bool
}

// Stop asks the runner of name in repo to stop: a run holding a slot aborts
// its commit and frees the slot, a waiting one leaves the line. It sends the
// runner SIGTERM, which `commit-queue run` handles by interrupting the commit
// and every process under it. The owner is checked to be a commit-queue
// process first, so a pid the system has reused is never signalled.
func (q *Queue) Stop(name, repo string) (Stopped, error) {
	target, err := q.stopTarget(name, repo)
	if err != nil {
		return Stopped{}, err
	}
	if !q.processAlive(target.PID) {
		return Stopped{}, fmt.Errorf("%w: %s (its runner is gone)", ErrNotQueued, name)
	}
	if !isCommitQueueProcess(target.PID) {
		return Stopped{}, ErrNotARunner
	}
	// Before the signal: the runner clears its control file as it exits.
	ref := RunRef{Name: name, Repo: repo}
	if err := q.markStopping(ref, q.now().UnixMilli(), q.source); err != nil {
		return Stopped{}, err
	}
	if err := terminate(target.PID); err != nil {
		_ = q.markStopping(ref, 0, "")
		return Stopped{}, fmt.Errorf("commitqueue: signal %s (pid %d): %w", name, target.PID, err)
	}
	return target, nil
}

// markStopping records when and from where ref was asked to stop, for the
// dashboard and the run's log. The first request of several stays; at 0 takes it
// back.
func (q *Queue) markStopping(ref RunRef, at int64, by string) error {
	return q.UpdateControl(ref, func(ctl *RunControl) {
		if at == 0 || ctl.StopAt == 0 {
			ctl.StopAt, ctl.StopBy = at, by
		}
	})
}

// stopTarget finds the slot, or failing that the ticket, of name in repo.
func (q *Queue) stopTarget(name, repo string) (Stopped, error) {
	snap, err := q.Snapshot()
	if err != nil {
		return Stopped{}, err
	}
	for _, s := range snap.Held {
		if s.Name == name && s.Repo == repo {
			return Stopped{Held: true, Slot: s.Number, PID: s.PID}, nil
		}
	}
	for _, t := range snap.Waiting {
		if t.Name == name && t.Repo == repo {
			return Stopped{PID: t.PID}, nil
		}
	}
	return Stopped{}, fmt.Errorf("%w: %s", ErrNotQueued, name)
}
