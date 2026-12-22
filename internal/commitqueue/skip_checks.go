package commitqueue

import (
	"errors"
	"fmt"
)

var (
	// ErrChecksSkipped is what Acquire returns when someone asked to skip
	// all the caller's checks: it has left the line, holds no slot, and
	// should commit without its hooks.
	ErrChecksSkipped = errors.New("commitqueue: all checks skipped on request")
	// ErrCannotSkipChecks: SkipChecks named a run that does not take it.
	ErrCannotSkipChecks = errors.New("commitqueue: this run cannot skip all its checks: it was queued by an older commit-queue, or by acquire")
)

// SkipChecks asks a run to commit without its remaining checks. A waiting run
// leaves the line and commits at once. A running one ends what it is running,
// starts nothing more, and commits; a pause is lifted so it can.
//
// The request is made under the lock that grants and frees slots, so a run
// sees it exactly once, either in the line or while it holds its slot. One that
// has already let go of its slot is over, and gets ErrNotQueued.
func (q *Queue) SkipChecks(ref RunRef) error {
	return q.withLock(func() error {
		able, err := q.canSkipChecks(ref)
		if err != nil {
			return err
		}
		if !able {
			return fmt.Errorf("%w: %s", ErrCannotSkipChecks, ref.Name)
		}
		return q.updateControlLocked(ref, func(ctl *RunControl) {
			ctl.SkipChecks = true
			ctl.PausedAt = 0
		})
	})
}

// canSkipChecks finds ref's slot or ticket. Call it with the lock held.
func (q *Queue) canSkipChecks(ref RunRef) (bool, error) {
	held, err := q.heldSlots()
	if err != nil {
		return false, err
	}
	for _, s := range held {
		if s.Name == ref.Name && s.Repo == ref.Repo {
			return s.CanSkipChecks, nil
		}
	}
	waiting, err := q.tickets()
	if err != nil {
		return false, err
	}
	for _, t := range waiting {
		if t.Name == ref.Name && t.Repo == ref.Repo {
			return t.CanSkipChecks, nil
		}
	}
	return false, fmt.Errorf("%w: %s", ErrNotQueued, ref.Name)
}

// takeChecksSkip takes t out of the line when its checks were asked to be
// skipped, and says whether it did. Call it with the lock held.
func (q *Queue) takeChecksSkip(t Ticket) (bool, error) {
	if !t.CanSkipChecks {
		return false, nil
	}
	ctl, err := q.ReadControl(RunRef{Name: t.Name, Repo: t.Repo})
	if err != nil || !ctl.SkipChecks {
		return false, err
	}
	return true, removeIfExists(q.ticketPath(t.ID))
}

func skippedError(skipped bool) error {
	if skipped {
		return ErrChecksSkipped
	}
	return nil
}
