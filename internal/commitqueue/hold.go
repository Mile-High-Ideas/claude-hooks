package commitqueue

// someoneCanReplace reports whether another waiter would be served if ref gave
// up its slot: one that is not on hold, whose runner lives, and that may run
// where ref's slot is. A waiter pinned to another, busy target cannot. Call it
// with the lock held.
func (q *Queue) someoneCanReplace(ref RunRef) (bool, error) {
	held, err := q.heldSlots()
	if err != nil {
		return false, err
	}
	var others []Slot
	for _, s := range held {
		if s.Name != ref.Name || s.Repo != ref.Repo {
			others = append(others, s)
		}
	}
	tickets, err := q.tickets()
	if err != nil {
		return false, err
	}
	var waiting []Ticket
	for _, t := range tickets {
		if t.HeldAt == 0 && q.processAlive(t.PID) {
			waiting = append(waiting, t)
		}
	}
	remotes := q.currentRemotes()
	if len(remotes) == 0 {
		return len(waiting) > 0 && len(freeSlotNumbers(others, q.slots)) > 0, nil
	}
	local := capacity{target: TargetLocal, slots: q.slots, used: localUsed(others)}
	return len(assignTargets(waiting, q.targetOf, local, remoteCapacities(remotes, others, q.workerOf))) > 0, nil
}

// releaseHold lets ref's ticket, if it is on hold, take its turn. Call it with
// the lock held.
func (q *Queue) releaseHold(ref RunRef) error {
	waiting, err := q.tickets()
	if err != nil {
		return err
	}
	for _, t := range waiting {
		if t.Name == ref.Name && t.Repo == ref.Repo && t.HeldAt > 0 {
			t.HeldAt = 0
			return replaceJSON(q.ticketPath(t.ID), t)
		}
	}
	return nil
}
