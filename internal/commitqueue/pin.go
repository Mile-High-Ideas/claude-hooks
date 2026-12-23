package commitqueue

import "time"

// Pin is where a waiting run was asked to run its checks.
type Pin struct {
	// Target is TargetLocal, a worker's name, or "" for automatic.
	Target string
	// By and At say from where it was last changed, such as "the dashboard",
	// and when. Both are zero when no one changed it.
	By string
	At time.Time
	// Err is set while the pin cannot be read. The run waits then: it may be
	// pinned to a target that is not free.
	Err error
}

// unreadablePin is the target of a run whose pin cannot be read. No target has
// that name, so the run is passed over until it can be.
const unreadablePin = "?"

// pinWatch tells a waiting run about changes to its pin.
type pinWatch struct {
	tell   func(Pin)
	last   string
	failed bool
}

// watchPin starts watching t's pin, from what it is now.
func (q *Queue) watchPin(t Ticket, tell func(Pin)) *pinWatch {
	if tell == nil || !t.Scheduled {
		return nil
	}
	ctl, _ := q.readPin(t)
	return &pinWatch{tell: tell, last: ctl.Target}
}

// check reports a change since the last check, and the first of a row of
// failures to read the pin.
func (w *pinWatch) check(q *Queue, t Ticket) {
	if w == nil {
		return
	}
	ctl, err := q.readPin(t)
	if err != nil {
		if !w.failed {
			w.tell(Pin{Err: err})
		}
		w.failed = true
		return
	}
	w.failed = false
	if ctl.Target == w.last {
		return
	}
	w.last = ctl.Target
	pin := Pin{Target: ctl.Target, By: ctl.TargetBy}
	if ctl.TargetAt > 0 {
		pin.At = time.UnixMilli(ctl.TargetAt)
	}
	w.tell(pin)
}

func (q *Queue) readPin(t Ticket) (RunControl, error) {
	return q.ReadControl(RunRef{Name: t.Name, Repo: t.Repo})
}
