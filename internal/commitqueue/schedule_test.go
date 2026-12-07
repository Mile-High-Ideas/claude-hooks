package commitqueue

import (
	"context"
	"reflect"
	"testing"
	"time"
)

func tickets(names ...string) []Ticket {
	out := make([]Ticket, len(names))
	for i, n := range names {
		out[i] = Ticket{ID: n, Name: n}
	}
	return out
}

func TestAssignTargets(t *testing.T) {
	cases := []struct {
		name    string
		line    []string
		pinned  map[string]string
		local   capacity
		remotes []capacity
		want    map[string]string
	}{
		{
			name:    "auto runs spread over the targets by share in use",
			line:    []string{"a", "b", "c", "d", "e"},
			local:   capacity{target: "local", slots: 2},
			remotes: []capacity{{target: "tower", slots: 2}, {target: "m1", slots: 1}},
			// all at 0: tower first (remotes before local on a tie); then
			// m1 (0 < tower's 0.5), then local, then tower and local at 0.5.
			want: map[string]string{"a": "tower", "b": "m1", "c": "local", "d": "tower", "e": "local"},
		},
		{
			name:    "a run pinned to a busy target does not block the runs behind it",
			line:    []string{"pinned", "auto"},
			pinned:  map[string]string{"pinned": "m1"},
			local:   capacity{target: "local", slots: 2},
			remotes: []capacity{{target: "m1", slots: 1, used: 1}},
			want:    map[string]string{"auto": "local"},
		},
		{
			name:    "pinned runs take their own target in line order",
			line:    []string{"a", "b", "c"},
			pinned:  map[string]string{"a": "local", "b": "tower", "c": "tower"},
			local:   capacity{target: "local", slots: 2},
			remotes: []capacity{{target: "tower", slots: 1}},
			want:    map[string]string{"a": "local", "b": "tower"},
		},
		{
			name:    "an earlier pinned run gets its target before a later auto run",
			line:    []string{"auto", "pinned"},
			pinned:  map[string]string{"pinned": "tower"},
			local:   capacity{target: "local", slots: 1, used: 1},
			remotes: []capacity{{target: "tower", slots: 1}},
			want:    map[string]string{"auto": "tower"},
		},
		{
			name: "a run pinned to an unknown worker waits",
			line: []string{"a", "b"},
			pinned: map[string]string{
				"a": "gone",
			},
			local: capacity{target: "local", slots: 1},
			want:  map[string]string{"b": "local"},
		},
		{
			name:    "everything full: nobody starts",
			line:    []string{"a"},
			local:   capacity{target: "local", slots: 2, used: 2},
			remotes: []capacity{{target: "tower", slots: 2, used: 2}},
			want:    map[string]string{},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := assignTargets(tickets(tc.line...), func(tk Ticket) string { return tc.pinned[tk.Name] }, tc.local, tc.remotes)
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("assignTargets() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestRemoteCapacitiesCountHoldsByTargetOrLabel(t *testing.T) {
	remotes := []Remote{
		{Name: "tower-ci", Label: "Tower", Slots: 2, Available: true},
		{Name: "m1-ci", Label: "M1", Slots: 1, Available: false},
	}
	held := []Slot{
		{Number: 0, Worker: "Tower", Target: "tower-ci"},
		{Number: 0, Worker: "Tower"}, // handed off by its own hook
		{Number: 1, Target: "local"},
	}
	got := remoteCapacities(remotes, held, nil)
	want := []capacity{{target: "tower-ci", slots: 2, used: 2}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("remoteCapacities() = %+v, want %+v (an unavailable worker takes nothing)", got, want)
	}
}

// newScheduledQueue is a queue with remote workers.
func newScheduledQueue(t *testing.T, slots int, remotes ...Remote) *Queue {
	t.Helper()
	q, _, _ := newTestQueue(t, slots)
	q.remotes = func() []Remote { return remotes }
	return q
}

func TestScheduledQueueSendsRunsToWorkersAndKeepsLocalSlotsFree(t *testing.T) {
	q := newScheduledQueue(t, 1,
		Remote{Name: "tower-ci", Label: "Tower", Slots: 1, Available: true},
		Remote{Name: "m1-ci", Label: "M1", Slots: 1, Available: true},
	)
	a := mustAcquire(t, q, scheduled("a", 100))
	b := mustAcquire(t, q, scheduled("b", 101))
	c := mustAcquire(t, q, scheduled("c", 102))
	got := []string{a.Target, b.Target, c.Target}
	want := []string{"tower-ci", "m1-ci", TargetLocal}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("targets = %v, want %v", got, want)
	}
	if !a.Remote() || a.Worker != "Tower" || c.Number != 1 {
		t.Errorf("a = %+v, c = %+v; want a remote hold on Tower and c in slot-1", a, c)
	}
	for _, name := range []string{"a", "b", "c"} {
		if held, _ := q.Holds(name, "/repo"); !held {
			t.Errorf("Holds(%s) = false", name)
		}
	}
	// Every target is full now: the next waits until one frees up.
	next := startWaiting(t, q, scheduled("d", 103))
	if _, err := q.Release("b", "/repo"); err != nil {
		t.Fatal(err)
	}
	if s := receive(t, next, "d"); s.Target != "m1-ci" {
		t.Errorf("d got %q, want the freed m1-ci", s.Target)
	}
}

func TestScheduledQueueRunsPinnedLocalPastABusyPin(t *testing.T) {
	q := newScheduledQueue(t, 1, Remote{Name: "m1-ci", Label: "M1", Slots: 1, Available: true})
	mustAcquire(t, q, scheduled("busy-m1", 100)) // takes m1 (remote before local)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// "pinned" waits for m1; "later" is automatic and must not wait behind it.
	pinnedRef := RunRef{Name: "pinned", Repo: "/repo"}
	if err := q.UpdateControl(pinnedRef, func(c *RunControl) { c.Target = "m1-ci" }); err != nil {
		t.Fatal(err)
	}
	pinned := startWaiting(t, q, scheduled("pinned", 200))
	later, err := q.Acquire(ctx, scheduled("later", 201), nil, nil)
	if err != nil {
		t.Fatalf("Acquire(later) = %v", err)
	}
	if later.Target != TargetLocal {
		t.Errorf("later got %q, want local while m1 is busy", later.Target)
	}
	select {
	case s := <-pinned:
		t.Fatalf("pinned started on %q while m1 was busy", s.Target)
	case <-time.After(50 * time.Millisecond):
	}
	if _, err := q.Release("busy-m1", "/repo"); err != nil {
		t.Fatal(err)
	}
	if s := receive(t, pinned, "pinned"); s.Target != "m1-ci" {
		t.Errorf("pinned got %q, want m1-ci", s.Target)
	}
}

func TestQueueWithoutRemotesIsFirstComeFirstServed(t *testing.T) {
	q := newScheduledQueue(t, 1) // Remotes set, but empty
	s := mustAcquire(t, q, caller("a", 100))
	if s.Number != 1 || s.Target != "" {
		t.Errorf("slot = %+v, want slot-1 with no target", s)
	}
}

// scheduled is a caller whose repository takes targets.
func scheduled(name string, pid int) Caller {
	c := caller(name, pid)
	c.Scheduled = true
	return c
}

// A ticket without Scheduled, such as one written by a runner from before
// targets, is served first come, first served on this machine's slots: the
// queue never counts it toward a worker.
func TestUnscheduledRunsStayLocalAndInOrder(t *testing.T) {
	q := newScheduledQueue(t, 1, Remote{Name: "tower-ci", Label: "Tower", Slots: 2, Available: true})
	first := mustAcquire(t, q, caller("first", 100))
	if first.Number != 1 || first.Remote() {
		t.Fatalf("first = %+v, want slot-1 on this machine", first)
	}
	second := startWaiting(t, q, caller("second", 101))
	// A scheduled run behind it goes to the free worker; second keeps waiting
	// for the local slot.
	if s := mustAcquire(t, q, scheduled("third", 102)); s.Target != "tower-ci" {
		t.Errorf("third got %q, want tower-ci", s.Target)
	}
	if _, err := q.Release("first", "/repo"); err != nil {
		t.Fatal(err)
	}
	if s := receive(t, second, "second"); s.Number != 1 || s.Remote() {
		t.Errorf("second = %+v, want slot-1", s)
	}
}

// A run that keeps this machine's slot while its hook sends the checks to a
// worker fills that worker: the incident was a third run sent to a Tower two
// such runs already filled while the M1 sat idle.
func TestRemoteCapacitiesCountLocalSlotsRunningOnAWorker(t *testing.T) {
	remotes := []Remote{
		{Name: "tower-ci", Label: "Tower", Slots: 2, Available: true},
		{Name: "m1-ci", Label: "M1", Slots: 1, Available: true},
	}
	held := []Slot{
		{Number: 1, Name: "by-name", Target: "local"},
		{Number: 2, Name: "by-label", Target: "local"},
		{Number: 3, Name: "here", Target: "local"},
		{Number: 0, Name: "handed-off", Worker: "Tower", Target: "tower-ci"},
	}
	workerOf := func(s Slot) string {
		switch s.Name {
		case "by-name":
			return "tower-ci"
		case "by-label":
			return "Tower"
		case "handed-off":
			return "tower-ci" // a remote hold is counted once, by its target
		}
		return ""
	}
	got := remoteCapacities(remotes, held, workerOf)
	want := []capacity{{target: "tower-ci", slots: 2, used: 3}, {target: "m1-ci", slots: 1, used: 0}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("remoteCapacities() = %+v, want %+v", got, want)
	}
	assigned := assignTargets([]Ticket{{ID: "next", Scheduled: true}}, func(Ticket) string { return "" },
		capacity{target: TargetLocal, slots: 3, used: 3}, got)
	if assigned["next"] != "m1-ci" {
		t.Errorf("the next automatic run went to %q, want m1-ci (Tower is full)", assigned["next"])
	}
}
