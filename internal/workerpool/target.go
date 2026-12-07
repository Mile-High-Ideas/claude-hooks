package workerpool

import (
	"fmt"
	"slices"
)

// Target is a place a person can send a queued run's checks.
type Target struct {
	// Value is what goes in the run's control: "" for automatic, "local",
	// or a worker's name.
	Value string `json:"value"`
	// Label is what the dashboard shows, such as "Auto", "M4" or "Tower".
	Label string `json:"label"`
}

// Values a Target can have besides a worker's name. They match commitqueue's
// TargetAuto (stored as "") and TargetLocal.
const (
	TargetAutoValue  = ""
	TargetLocalValue = "local"
)

// Targets lists where a run can be sent: automatic, this machine, then each
// enabled worker in the workers file's order.
func (p Pool) Targets() []Target {
	out := []Target{{Value: TargetAutoValue, Label: "Auto"}, {Value: TargetLocalValue, Label: p.LocalLabel}}
	for _, w := range p.Workers {
		if w.IsEnabled() {
			out = append(out, Target{Value: w.Name, Label: w.Label})
		}
	}
	return out
}

// HasTarget reports whether value is one of p's targets. "auto" counts as
// automatic.
func (p Pool) HasTarget(value string) bool {
	if value == "auto" {
		return true
	}
	return slices.ContainsFunc(p.Targets(), func(t Target) bool { return t.Value == value })
}

// Find returns the worker named name.
func (p Pool) Find(name string) (Worker, bool) {
	i := slices.IndexFunc(p.Workers, func(w Worker) bool { return w.Name == name })
	if i < 0 {
		return Worker{}, false
	}
	return p.Workers[i], true
}

// PickOnly chooses the one worker a person forced, from its probe: reachable
// is enough, since the run then waits there for a slot if it must. Needs and
// prefer do not apply. It fails when the worker cannot take the run at all.
func PickOnly(st Status) (Choice, error) {
	w := st.Worker
	if !w.IsEnabled() {
		return Choice{}, fmt.Errorf("worker %s is disabled in the workers file", w.Name)
	}
	if !st.Reachable {
		return Choice{}, fmt.Errorf("worker %s is unreachable: %s", w.Name, st.Error)
	}
	reason := fmt.Sprintf("forced: %s, %d of %d slots free", w.Name, st.Free(), w.Slots)
	if st.Free() == 0 {
		reason = fmt.Sprintf("forced: %s busy (%d/%d), waiting for a slot there", w.Name, st.Held, w.Slots)
	}
	return Choice{Worker: &w, Free: st.Free(), Reason: reason}, nil
}
