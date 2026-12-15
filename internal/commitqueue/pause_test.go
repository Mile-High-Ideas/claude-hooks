package commitqueue

import (
	"errors"
	"testing"
)

func TestPauseAndResumeARunningRun(t *testing.T) {
	q, _, clock := newTestQueue(t, 1)
	mustAcquire(t, q, caller("running", 100))
	ref := RunRef{Name: "running", Repo: "/repo"}
	if err := q.Skip(ref, EndToEndStep); err != nil {
		t.Fatal(err)
	}

	if err := q.Pause(ref); err != nil {
		t.Fatalf("Pause = %v", err)
	}
	ctl, err := q.ReadControl(ref)
	if err != nil || !ctl.Paused() {
		t.Fatalf("control = %+v, %v; want paused", ctl, err)
	}
	first := ctl.PausedAt
	clock.advance(60_000_000_000)
	if err := q.Pause(ref); err != nil {
		t.Fatalf("second Pause = %v", err)
	}
	if ctl, _ := q.ReadControl(ref); ctl.PausedAt != first {
		t.Errorf("pausedAt moved from %d to %d on a second pause", first, ctl.PausedAt)
	}

	if err := q.Resume(ref); err != nil {
		t.Fatalf("Resume = %v", err)
	}
	ctl, _ = q.ReadControl(ref)
	if ctl.Paused() {
		t.Errorf("still paused after Resume: %+v", ctl)
	}
	if len(ctl.Skip) != 1 {
		t.Errorf("skip list = %v, want it kept through pause and resume", ctl.Skip)
	}
}

func TestPauseRefusesAWaitingOrUnknownRun(t *testing.T) {
	q, _, _ := newTestQueue(t, 1)
	mustAcquire(t, q, caller("running", 100))
	startWaiting(t, q, caller("waiting", 200))

	if err := q.Pause(RunRef{Name: "waiting", Repo: "/repo"}); !errors.Is(err, ErrNotRunning) {
		t.Errorf("Pause(waiting) = %v, want ErrNotRunning", err)
	}
	if ctl, _ := q.ReadControl(RunRef{Name: "waiting", Repo: "/repo"}); ctl.Paused() {
		t.Error("a waiting run was marked paused")
	}
	if err := q.Pause(RunRef{Name: "ghost", Repo: "/repo"}); !errors.Is(err, ErrNotQueued) {
		t.Errorf("Pause(ghost) = %v, want ErrNotQueued", err)
	}
	if err := q.Resume(RunRef{Name: "ghost", Repo: "/repo"}); !errors.Is(err, ErrNotQueued) {
		t.Errorf("Resume(ghost) = %v, want ErrNotQueued", err)
	}
}
