package commitqueue

import (
	"errors"
	"testing"
	"time"
)

func TestHandoffFreesTheSlotForTheNextWaiter(t *testing.T) {
	q, _, _ := newTestQueue(t, 1)
	mustAcquire(t, q, caller("remote-run", 100))
	next := startWaiting(t, q, caller("next", 200))

	handed, err := q.Handoff("remote-run", "/repo", "Tower")
	if err != nil {
		t.Fatalf("Handoff() = %v", err)
	}
	if handed != 1 {
		t.Errorf("Handoff() handed back slot-%d, want slot-1", handed)
	}
	if got := receive(t, next, "next"); got.Number != 1 {
		t.Errorf("next got slot-%d, want slot-1", got.Number)
	}
	held, err := q.Holds("remote-run", "/repo")
	if err != nil || !held {
		t.Errorf("Holds(remote-run) = %v, %v; a handed-off run still holds its run", held, err)
	}
}

func TestHandoffRecordsTheWorkerAndLocalSlot(t *testing.T) {
	q, _, _ := newTestQueue(t, 2)
	mustAcquire(t, q, caller("a", 100))
	mustAcquire(t, q, caller("b", 101))
	if _, err := q.Handoff("b", "/repo", "M1"); err != nil {
		t.Fatalf("Handoff() = %v", err)
	}
	snap, err := q.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot() = %v", err)
	}
	var remote *Slot
	for i, s := range snap.Held {
		if s.Name == "b" {
			remote = &snap.Held[i]
		}
	}
	if remote == nil {
		t.Fatalf("b is no longer listed as held: %+v", snap.Held)
	}
	if !remote.Remote() || remote.Worker != "M1" || remote.LocalSlot != 2 {
		t.Errorf("b = %+v, want a remote hold on M1 from slot-2", *remote)
	}
}

func TestHandoffTwiceIsANoOp(t *testing.T) {
	q, _, _ := newTestQueue(t, 1)
	mustAcquire(t, q, caller("a", 100))
	if _, err := q.Handoff("a", "/repo", "Tower"); err != nil {
		t.Fatalf("first Handoff() = %v", err)
	}
	handed, err := q.Handoff("a", "/repo", "Tower")
	if err != nil || handed != 0 {
		t.Errorf("second Handoff() = %d, %v; want 0, nil", handed, err)
	}
}

func TestHandoffWithoutASlotFails(t *testing.T) {
	q, _, _ := newTestQueue(t, 1)
	if _, err := q.Handoff("ghost", "/repo", "Tower"); !errors.Is(err, ErrNoLocalSlot) {
		t.Errorf("Handoff(ghost) = %v, want ErrNoLocalSlot", err)
	}
	if _, err := q.Handoff("ghost", "/repo", ""); err == nil {
		t.Error("Handoff with no worker label succeeded")
	}
}

func TestReleaseRemovesARemoteHold(t *testing.T) {
	q, _, _ := newTestQueue(t, 1)
	mustAcquire(t, q, caller("a", 100))
	if _, err := q.Handoff("a", "/repo", "Tower"); err != nil {
		t.Fatalf("Handoff() = %v", err)
	}
	freed, err := q.Release("a", "/repo")
	if err != nil {
		t.Fatalf("Release() = %v", err)
	}
	if len(freed) != 0 {
		t.Errorf("Release() freed %v; a remote hold frees no numbered slot", freed)
	}
	if names := holders(t, q); len(names) != 0 {
		t.Errorf("holders after Release = %v, want none", names)
	}
}

func TestDeadRemoteHoldIsReaped(t *testing.T) {
	q, procs, _ := newTestQueue(t, 1)
	mustAcquire(t, q, caller("a", 100))
	if _, err := q.Handoff("a", "/repo", "Tower"); err != nil {
		t.Fatalf("Handoff() = %v", err)
	}
	procs.kill(100)
	// The name can queue again only once the dead hold is gone.
	mustAcquire(t, q, caller("a", 300))
	if names := holders(t, q); len(names) != 1 {
		t.Errorf("holders = %v, want only the new run", names)
	}
}

func TestStaleRemoteHoldIsReaped(t *testing.T) {
	q, _, clock := newTestQueue(t, 1)
	mustAcquire(t, q, caller("a", 100))
	if _, err := q.Handoff("a", "/repo", "Tower"); err != nil {
		t.Fatalf("Handoff() = %v", err)
	}
	clock.advance(2 * time.Hour)
	mustAcquire(t, q, caller("b", 200))
	for _, n := range holders(t, q) {
		if n == "a" {
			t.Errorf("a's remote hold outlived StaleAfter")
		}
	}
}

func TestRemoteHoldsDoNotCountAgainstSlots(t *testing.T) {
	q, _, _ := newTestQueue(t, 1)
	for i, name := range []string{"a", "b", "c"} {
		mustAcquire(t, q, caller(name, 100+i))
		if _, err := q.Handoff(name, "/repo", "Tower"); err != nil {
			t.Fatalf("Handoff(%s) = %v", name, err)
		}
	}
	s := mustAcquire(t, q, caller("local", 200))
	if s.Number != 1 {
		t.Errorf("local got slot-%d, want slot-1 with three runs handed off", s.Number)
	}
}
