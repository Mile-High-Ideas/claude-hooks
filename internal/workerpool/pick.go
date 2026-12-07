package workerpool

import (
	"fmt"
	"slices"
	"strings"
)

// Choice is where a run should go: a worker, or this machine when Worker
// is nil.
type Choice struct {
	Worker *Worker `json:"worker"`
	// Free is the chosen worker's free slots when it was probed.
	Free int `json:"free"`
	// Reason says why, for the commit-queue dashboard's tooltip and the
	// run log, such as "auto: tower-ci 2 of 2 slots free".
	Reason string `json:"reason"`
}

// Local reports whether the run should stay on this machine.
func (c Choice) Local() bool { return c.Worker == nil }

// PickOrQueue is Pick, except that when every capable reachable worker is
// busy it still chooses the best of them, whose slot the run then waits
// for on the worker, rather than keeping the run on this machine.
func PickOrQueue(statuses []Status, needs, prefer []string) Choice {
	choice := Pick(statuses, needs, prefer)
	if !choice.Local() {
		return choice
	}
	var busy []Status
	for _, st := range statuses {
		if st.Worker.IsEnabled() && st.Worker.Has(needs) && st.Reachable {
			busy = append(busy, st)
		}
	}
	if len(busy) == 0 {
		return choice
	}
	best := slices.MinFunc(busy, func(a, b Status) int { return compareStatus(a, b, prefer) })
	w := best.Worker
	return Choice{Worker: &w, Reason: fmt.Sprintf("auto: %s busy (%d/%d), waiting for a slot there", w.Name, best.Held, w.Slots)}
}

// Pick chooses among probed workers for a run that needs every capability
// in needs, and would rather have those in prefer. A worker is a candidate
// when it is enabled, reachable, has the needs and has a free slot.
// Candidates are ranked by how many of prefer they have, then by the share
// of their slots held, then by load per CPU, then by their order in the
// workers file. With no candidate the run stays local.
func Pick(statuses []Status, needs, prefer []string) Choice {
	var candidates []Status
	var unreachable, busy []string
	capable := 0
	for _, st := range statuses {
		w := st.Worker
		if !w.IsEnabled() || !w.Has(needs) {
			continue
		}
		capable++
		switch {
		case !st.Reachable:
			unreachable = append(unreachable, w.Name)
		case st.Free() == 0:
			busy = append(busy, fmt.Sprintf("%s %d/%d", w.Name, st.Held, w.Slots))
		default:
			candidates = append(candidates, st)
		}
	}
	if len(candidates) == 0 {
		return Choice{Reason: noCandidateReason(capable, needs, unreachable, busy)}
	}
	best := slices.MinFunc(candidates, func(a, b Status) int { return compareStatus(a, b, prefer) })
	w := best.Worker
	return Choice{
		Worker: &w,
		Free:   best.Free(),
		Reason: fmt.Sprintf("auto: %s %d of %d slots free", w.Name, best.Free(), w.Slots),
	}
}

// compareStatus orders a before b when a is the better choice. MinFunc
// keeps the first of equals, so the workers file's order breaks ties.
func compareStatus(a, b Status, prefer []string) int {
	if pa, pb := preferred(a.Worker, prefer), preferred(b.Worker, prefer); pa != pb {
		return pb - pa
	}
	if ha, hb := heldShare(a), heldShare(b); ha != hb {
		if ha < hb {
			return -1
		}
		return 1
	}
	if la, lb := loadPerCPU(a), loadPerCPU(b); la != lb {
		if la < lb {
			return -1
		}
		return 1
	}
	return 0
}

func preferred(w Worker, prefer []string) int {
	n := 0
	for _, p := range prefer {
		if w.Has([]string{p}) {
			n++
		}
	}
	return n
}

func heldShare(st Status) float64 {
	return float64(st.Held) / float64(st.Worker.Slots)
}

func loadPerCPU(st Status) float64 {
	if st.CPUs <= 0 {
		return st.Load1
	}
	return st.Load1 / float64(st.CPUs)
}

func noCandidateReason(capable int, needs, unreachable, busy []string) string {
	if capable == 0 {
		if len(needs) == 0 {
			return "auto: no enabled worker"
		}
		return "auto: no enabled worker has " + strings.Join(needs, ",")
	}
	var parts []string
	if len(unreachable) > 0 {
		parts = append(parts, strings.Join(unreachable, ", ")+" unreachable")
	}
	if len(busy) > 0 {
		parts = append(parts, "busy: "+strings.Join(busy, ", "))
	}
	return "auto: " + strings.Join(parts, "; ")
}
