package commitqueue

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestSkipChecksTakesAWaiterOutOfTheLine(t *testing.T) {
	q := newSkipQueue(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := q.Acquire(ctx, Caller{Name: "runs", Repo: "/repo", CanSkipChecks: true}, nil, nil); err != nil {
		t.Fatal(err)
	}
	waiting := make(chan int, 1)
	done := make(chan error, 1)
	go func() {
		_, err := q.Acquire(ctx, Caller{Name: "waits", Repo: "/repo", CanSkipChecks: true}, func(p int) { waiting <- p }, nil)
		done <- err
	}()
	<-waiting

	if err := q.Pause(RunRef{"runs", "/repo"}); err != nil {
		t.Fatal(err)
	}
	if err := q.SkipChecks(RunRef{"runs", "/repo"}); err != nil {
		t.Errorf("a run with a slot: %v", err)
	}
	if ctl, err := q.ReadControl(RunRef{"runs", "/repo"}); err != nil || !ctl.SkipChecks || ctl.Paused() {
		t.Errorf("control = %+v, %v; want the skip asked and the pause lifted", ctl, err)
	}
	if err := q.SkipChecks(RunRef{"waits", "/other"}); !errors.Is(err, ErrNotQueued) {
		t.Errorf("another repository's name: %v, want ErrNotQueued", err)
	}
	if err := q.SkipChecks(RunRef{"waits", "/repo"}); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, ErrChecksSkipped) {
		t.Errorf("Acquire = %v, want ErrChecksSkipped", err)
	}
	snap, err := q.Snapshot()
	if err != nil || len(snap.Waiting) != 0 || len(snap.Held) != 1 {
		t.Errorf("after the skip: %+v, %v; want only the holder", snap, err)
	}
	if err := q.SkipChecks(RunRef{"waits", "/repo"}); !errors.Is(err, ErrNotQueued) {
		t.Errorf("a second request: %v, want ErrNotQueued", err)
	}
}

func TestSkipChecksRefusesAWaiterThatCannot(t *testing.T) {
	q := newSkipQueue(t)
	ticket, _, err := q.enqueue(Caller{Name: "old", Repo: "/repo"})
	if err != nil {
		t.Fatal(err)
	}
	if err := q.SkipChecks(RunRef{"old", "/repo"}); !errors.Is(err, ErrCannotSkipChecks) {
		t.Errorf("SkipChecks = %v, want ErrCannotSkipChecks", err)
	}
	if ctl, err := q.ReadControl(RunRef{"old", "/repo"}); err != nil || ctl.SkipChecks {
		t.Errorf("a refused request was recorded: %+v, %v", ctl, err)
	}
	if err := q.dropTicket(ticket); err != nil {
		t.Fatal(err)
	}
}

// The request races the grant of a free slot. Whichever comes first, an
// accepted request reaches the run: in the line, or in its control file.
func TestSkipChecksRacingAGrantHasOneOutcome(t *testing.T) {
	q := newSkipQueue(t)
	ref := RunRef{"racer", "/repo"}
	var skippedRuns, granted int
	for range 200 {
		var wg sync.WaitGroup
		var acquireErr, skipErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, acquireErr = q.Acquire(context.Background(), Caller{Name: ref.Name, Repo: ref.Repo, CanSkipChecks: true}, nil, nil)
		}()
		go func() {
			defer wg.Done()
			skipErr = q.SkipChecks(ref)
		}()
		wg.Wait()
		switch {
		case errors.Is(acquireErr, ErrChecksSkipped) && skipErr == nil:
			skippedRuns++
		case acquireErr == nil && skipErr == nil:
			if ctl, err := q.ReadControl(ref); err != nil || !ctl.SkipChecks {
				t.Fatalf("an accepted request is lost: %+v, %v", ctl, err)
			}
			granted++
		case acquireErr == nil && errors.Is(skipErr, ErrNotQueued):
			granted++
		default:
			t.Fatalf("Acquire = %v, SkipChecks = %v: not one clear outcome", acquireErr, skipErr)
		}
		if _, err := q.Release(ref.Name, ref.Repo); err != nil {
			t.Fatal(err)
		}
		if err := q.ClearControl(ref); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("skipped %d, granted %d", skippedRuns, granted)
}

func newSkipQueue(t *testing.T) *Queue {
	t.Helper()
	q, err := New(Options{Dir: t.TempDir(), Slots: 1, Poll: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	return q
}
