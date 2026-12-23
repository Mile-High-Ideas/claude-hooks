package commitqueue

// Remote is a worker the queue can send a run's checks to, besides this
// machine's own slots.
type Remote struct {
	// Name is the worker's name, the value of a run's target.
	Name string
	// Label is what logs and the dashboard show, such as "Tower".
	Label string
	// Slots is how many of the queue's runs it takes at once.
	Slots int
	// Available is false while the worker is known to be unreachable; it
	// takes no runs then.
	Available bool
}

// capacity is one target's slots while the line is being assigned.
type capacity struct {
	target string // TargetLocal or a worker name
	slots  int
	used   int
}

func (c *capacity) free() int { return c.slots - c.used }

func (c *capacity) share() float64 {
	if c.slots <= 0 {
		return 1
	}
	return float64(c.used) / float64(c.slots)
}

// assignTargets walks the line in serving order and gives each waiter a
// target with a free slot: the one it was pinned to, or for an automatic
// waiter the target with the smallest share of its slots in use (a remote
// before this machine on a tie, in the order given). A waiter whose target
// has no free slot is passed over, so it never holds up the waiters behind
// it; it keeps its place and is served when its target frees up. It returns
// each assigned ticket's target by ticket id.
func assignTargets(waiting []Ticket, targetOf func(Ticket) string, local capacity, remotes []capacity) map[string]string {
	all := append(append([]*capacity{}, ptrs(remotes)...), &local)
	byTarget := map[string]*capacity{}
	for _, c := range all {
		byTarget[c.target] = c
	}
	out := map[string]string{}
	for _, t := range waiting {
		var chosen *capacity
		if pinned := targetOf(t); pinned != "" {
			if c, ok := byTarget[pinned]; ok && c.free() > 0 {
				chosen = c
			}
		} else {
			for _, c := range all {
				if c.free() > 0 && (chosen == nil || c.share() < chosen.share()) {
					chosen = c
				}
			}
		}
		if chosen == nil {
			continue
		}
		chosen.used++
		out[t.ID] = chosen.target
	}
	return out
}

func ptrs(cs []capacity) []*capacity {
	out := make([]*capacity, len(cs))
	for i := range cs {
		out[i] = &cs[i]
	}
	return out
}

// remoteCapacities counts each available remote's runs among held: remote
// holds whose Target names it, or whose Worker label is its label (a run that
// handed its slot back on its own), and runs in this machine's slots whose
// checks workerOf says run on it (a hook that picked the worker itself and
// kept its slot, as for checks that still run here).
func remoteCapacities(remotes []Remote, held []Slot, workerOf func(Slot) string) []capacity {
	var out []capacity
	for _, r := range remotes {
		if !r.Available || r.Slots <= 0 {
			continue
		}
		c := capacity{target: r.Name, slots: r.Slots}
		for _, s := range held {
			if s.Remote() && (s.Target == r.Name || (s.Target == "" && s.Worker == r.Label)) {
				c.used++
				continue
			}
			if !s.Remote() && workerOf != nil {
				if w := workerOf(s); w != "" && (w == r.Name || w == r.Label) {
					c.used++
				}
			}
		}
		out = append(out, c)
	}
	return out
}

func localUsed(held []Slot) int {
	n := 0
	for _, s := range held {
		if !s.Remote() {
			n++
		}
	}
	return n
}

func labelOf(remotes []Remote, name string) string {
	for _, r := range remotes {
		if r.Name == name {
			return r.Label
		}
	}
	return name
}

// currentRemotes is the remote workers the queue schedules onto right now;
// none without Options.Remotes.
func (q *Queue) currentRemotes() []Remote {
	if q.remotes == nil {
		return nil
	}
	return q.remotes()
}

// scheduleGrant decides, with remote workers configured, whether t's turn has
// come and where: it fills in slot as one of this machine's numbered slots
// or as a remote hold on a worker, and reports false while t waits.
func (q *Queue) scheduleGrant(slot *Slot, t Ticket, waiting []Ticket, held []Slot, free []int, remotes []Remote) bool {
	local := capacity{target: TargetLocal, slots: q.slots, used: localUsed(held)}
	assigned := assignTargets(waiting, q.targetOf, local, remoteCapacities(remotes, held, q.workerOf))
	target, ok := assigned[t.ID]
	if !ok {
		return false
	}
	if target != TargetLocal {
		slot.Target = target
		slot.Worker = labelOf(remotes, target)
		return true
	}
	// This machine's numbered slots go to its local waiters in line order.
	index := 0
	for _, w := range waiting {
		if w.ID == t.ID {
			break
		}
		if assigned[w.ID] == TargetLocal {
			index++
		}
	}
	if index >= len(free) {
		return false
	}
	slot.Number = free[index]
	slot.Target = TargetLocal
	return true
}

// targetOf is the target a waiter was pinned to, from its control file: ""
// for automatic, unreadablePin when it cannot be read. A waiter that is not
// Scheduled is pinned to this machine.
func (q *Queue) targetOf(t Ticket) string {
	if !t.Scheduled {
		return TargetLocal
	}
	ctl, err := q.readPin(t)
	if err != nil {
		return unreadablePin
	}
	return ctl.Target
}
