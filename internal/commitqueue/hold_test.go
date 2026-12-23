package commitqueue

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestSomeoneCanReplace(t *testing.T) {
	workers := []Remote{{Name: "worker", Label: "Worker", Slots: 1, Available: true}}
	tests := []struct {
		name    string
		remotes []Remote
		waiting []Caller
		pin     string
		held    bool
		want    bool
	}{
		{"an empty line", nil, nil, "", false, false},
		{"another waiter", nil, []Caller{{Name: "next", Repo: "/other"}}, "", false, true},
		{"a waiter on hold", nil, []Caller{{Name: "next", Repo: "/other", Hold: true}}, "", false, false},
		{"a waiter pinned to a busy worker", workers, []Caller{{Name: "next", Repo: "/other", Scheduled: true}}, "worker", true, false},
		{"a waiter pinned here", workers, []Caller{{Name: "next", Repo: "/other", Scheduled: true}}, TargetLocal, true, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q, err := New(Options{Dir: t.TempDir(), Slots: 1, Poll: time.Millisecond, Remotes: func() []Remote { return tt.remotes }})
			if err != nil {
				t.Fatal(err)
			}
			for name, slot := range map[string]Slot{
				"running": {Number: 1, Name: "running", Repo: "/repo", PID: os.Getpid(), StartedAt: time.Now().UnixNano()},
				"busy":    {Name: "busy", Repo: "/repo", PID: os.Getpid(), StartedAt: time.Now().UnixNano(), Worker: "Worker", Target: "worker"},
			} {
				if name == "busy" && !tt.held {
					continue
				}
				if err := writeNewJSON(q.pathOf(slot), slot); err != nil {
					t.Fatal(err)
				}
			}
			for _, c := range tt.waiting {
				if _, _, err := q.enqueue(c); err != nil {
					t.Fatal(err)
				}
				if tt.pin != "" {
					if err := q.SetTarget(RunRef{c.Name, c.Repo}, tt.pin); err != nil {
						t.Fatal(err)
					}
				}
			}
			got, err := q.someoneCanReplace(RunRef{"running", "/repo"})
			if err != nil || got != tt.want {
				t.Errorf("someoneCanReplace = %v, %v; want %v", got, err, tt.want)
			}
		})
	}
}

// A run on hold takes no slot, does not hold up the run behind it, and is
// served as soon as it is resumed, which it hears of once.
func TestAHeldRunIsPassedOverUntilResumed(t *testing.T) {
	q, err := New(Options{Dir: t.TempDir(), Slots: 1, Poll: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	waiting := make(chan int, 1)
	served := make(chan error, 1)
	resumed := make(chan struct{}, 10)
	go func() {
		held := Caller{Name: "held", Repo: "/repo", Hold: true, OnResume: func() { resumed <- struct{}{} }}
		_, err := q.Acquire(ctx, held, func(p int) { waiting <- p }, nil)
		served <- err
	}()
	<-waiting
	if _, err := q.Acquire(ctx, Caller{Name: "behind", Repo: "/repo"}, nil, nil); err != nil {
		t.Fatalf("the run behind a held one: %v", err)
	}
	if _, err := q.Release("behind", "/repo"); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-served:
		t.Fatalf("served while on hold (%v)", err)
	case <-resumed:
		t.Fatal("told of a resume while on hold")
	case <-time.After(50 * time.Millisecond):
	}
	if _, err := q.Acquire(ctx, Caller{Name: "busy", Repo: "/repo"}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := q.Resume(RunRef{"held", "/repo"}); err != nil {
		t.Fatal(err)
	}
	// It hears so at once, also while it still waits for a slot.
	select {
	case <-resumed:
	case <-ctx.Done():
		t.Fatal("never told of the resume")
	}
	if _, err := q.Release("busy", "/repo"); err != nil {
		t.Fatal(err)
	}
	if err := <-served; err != nil {
		t.Errorf("after Resume: %v", err)
	}
	if len(resumed) > 0 {
		t.Error("told of one resume more than once")
	}
}

func TestAHeldRunKeepsItsHoldWhenTheLineIsReordered(t *testing.T) {
	q, err := New(Options{Dir: t.TempDir(), Slots: 1})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []Caller{{Name: "held", Repo: "/repo", Hold: true}, {Name: "other", Repo: "/repo"}} {
		if _, _, err := q.enqueue(c); err != nil {
			t.Fatal(err)
		}
	}
	if err := q.Move("held", "/repo", 2); err != nil {
		t.Fatal(err)
	}
	snap, err := q.Snapshot()
	if err != nil || len(snap.Waiting) != 2 || snap.Waiting[1].Name != "held" || snap.Waiting[1].HeldAt == 0 {
		t.Errorf("waiting = %+v, %v; want held second, still on hold", snap.Waiting, err)
	}
}
