package commitqueue

import (
	"errors"
	"fmt"
)

// ErrNoLocalSlot: Handoff found no numbered slot held by the run.
var ErrNoLocalSlot = errors.New("commitqueue: the run holds no slot on this machine")

// Handoff turns the numbered slot name holds for repo into a remote hold on
// worker (a label such as "Tower"), freeing the slot for the next waiter.
// A pre-commit hook calls it once its checks are on their way to a remote
// worker, so a run that leaves this machine idle does not keep a local slot.
// The run still counts as held for Holds, Stop, Release and the dashboard,
// and the runner's Release at the end removes the hold. It returns the slot
// handed back, and is a no-op returning 0 when the run already holds a
// remote hold.
func (q *Queue) Handoff(name, repo, worker string) (int, error) {
	if worker == "" {
		return 0, fmt.Errorf("commitqueue: handoff needs a worker label")
	}
	handed := 0
	err := q.withLock(func() error {
		held, err := q.heldSlots()
		if err != nil {
			return err
		}
		for _, s := range held {
			if s.Name != name || s.Repo != repo {
				continue
			}
			if s.Remote() {
				return nil
			}
			remote := s
			remote.Number = 0
			remote.Worker = worker
			remote.LocalSlot = s.Number
			if err := writeNewJSON(q.pathOf(remote), remote); err != nil {
				return err
			}
			handed = s.Number
			return removeIfExists(q.slotPath(s.Number))
		}
		return fmt.Errorf("%w: %s", ErrNoLocalSlot, name)
	})
	return handed, err
}
