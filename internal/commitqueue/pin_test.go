package commitqueue

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"
)

// pinnedWaiter queues a run pinned to a full worker, on a queue whose own slot
// is free, and returns what it is told about its pin and the slot it gets.
type pinnedWaiter struct {
	q    *Queue
	ref  RunRef
	slot chan Slot

	mu   sync.Mutex
	pins []Pin
}

func startPinned(t *testing.T) *pinnedWaiter {
	t.Helper()
	q, _, _ := newTestQueue(t, 1)
	q.remotes = func() []Remote { return []Remote{{Name: "tower-ci", Label: "Tower", Slots: 0, Available: true}} }
	q.source = "the dashboard"
	ctx, cancel := context.WithCancel(context.Background())
	over := make(chan struct{})
	w := &pinnedWaiter{q: q, ref: RunRef{Name: "pinned", Repo: "/repo"}, slot: make(chan Slot, 1)}
	if err := q.SetControlTarget(w.ref, "tower-ci"); err != nil {
		t.Fatal(err)
	}
	waiting := make(chan struct{})
	// The queue's folder is removed after this, so nothing may write there then.
	t.Cleanup(func() { cancel(); <-over })
	go func() {
		defer close(over)
		slot, err := q.Acquire(ctx, Caller{
			Name: w.ref.Name, Repo: w.ref.Repo, PID: 100, Scheduled: true,
			OnPin: func(p Pin) { w.mu.Lock(); w.pins = append(w.pins, p); w.mu.Unlock() },
		}, func(int) { close(waiting) }, nil)
		if err == nil {
			w.slot <- slot
		}
	}()
	select {
	case <-waiting:
	case <-time.After(5 * time.Second):
		t.Fatal("the run does not wait")
	}
	return w
}

func (w *pinnedWaiter) told() []Pin {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Clone(w.pins)
}

func (w *pinnedWaiter) waits(t *testing.T) {
	t.Helper()
	select {
	case slot := <-w.slot:
		t.Fatalf("the run started on %q although it is pinned to a full worker", slot.Target)
	case <-time.After(100 * time.Millisecond):
	}
}

// A run whose pin cannot be read may be pinned anywhere. It once counted as not
// pinned, and would have taken the first free slot.
func TestARunWaitsWhileItsPinCannotBeRead(t *testing.T) {
	w := startPinned(t)
	path := w.q.ControlPath(w.ref)
	good, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	replace := func(data []byte) {
		t.Helper()
		tmp := filepath.Join(filepath.Dir(path), "tmp")
		if err := os.WriteFile(tmp, data, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(tmp, path); err != nil {
			t.Fatal(err)
		}
	}
	replace([]byte("{"))
	w.waits(t)
	if told := w.told(); len(told) != 1 || told[0].Err == nil {
		t.Errorf("told %+v, want once that the pin cannot be read", told)
	}
	replace(good)
	w.waits(t)
	if told := w.told(); len(told) != 1 {
		t.Errorf("told %+v; the pin is the one it had", told)
	}
}

// The change and the start that follows it can be one check apart, and the run
// must hear of the change either way.
func TestARunHearsOfAChangedPinBeforeItStarts(t *testing.T) {
	w := startPinned(t)
	w.waits(t)
	if err := w.q.SetTarget(w.ref, TargetLocal); err != nil {
		t.Fatal(err)
	}
	select {
	case slot := <-w.slot:
		if slot.Target != TargetLocal {
			t.Errorf("started on %q, want this machine", slot.Target)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the run did not start on the target it was changed to")
	}
	told := w.told()
	if len(told) != 1 || told[0].Target != TargetLocal || told[0].By != "the dashboard" || told[0].At.IsZero() || told[0].Err != nil {
		t.Errorf("told %+v, want the new target, who and when", told)
	}
}
