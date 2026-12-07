package commitqueue

import (
	"errors"
	"testing"
)

func TestSetTargetOnAWaitingRun(t *testing.T) {
	q, _, _ := newTestQueue(t, 1)
	mustAcquire(t, q, caller("running", 100))
	startWaiting(t, q, caller("waiting", 200))
	ref := RunRef{Name: "waiting", Repo: "/repo"}

	if err := q.SetTarget(ref, "m1-ci"); err != nil {
		t.Fatalf("SetTarget(m1-ci) = %v", err)
	}
	ctl, err := q.ReadControl(ref)
	if err != nil || ctl.Target != "m1-ci" {
		t.Fatalf("control = %+v, %v; want target m1-ci", ctl, err)
	}
	if err := q.SetTarget(ref, TargetLocal); err != nil {
		t.Fatalf("SetTarget(local) = %v", err)
	}
	if ctl, _ := q.ReadControl(ref); ctl.Target != TargetLocal {
		t.Errorf("target = %q, want local", ctl.Target)
	}
	if err := q.SetTarget(ref, TargetAuto); err != nil {
		t.Fatalf("SetTarget(auto) = %v", err)
	}
	if ctl, _ := q.ReadControl(ref); ctl.Target != "" {
		t.Errorf("target after auto = %q, want none", ctl.Target)
	}
}

func TestSetTargetKeepsTheSkipList(t *testing.T) {
	q, _, _ := newTestQueue(t, 1)
	mustAcquire(t, q, caller("running", 100))
	startWaiting(t, q, caller("waiting", 200))
	ref := RunRef{Name: "waiting", Repo: "/repo"}
	if err := q.Skip(ref, EndToEndStep); err != nil {
		t.Fatal(err)
	}
	if err := q.SetTarget(ref, "tower-ci"); err != nil {
		t.Fatal(err)
	}
	ctl, _ := q.ReadControl(ref)
	if len(ctl.Skip) != 1 || ctl.Target != "tower-ci" {
		t.Errorf("control = %+v, want the skip kept and the target set", ctl)
	}
}

func TestSetTargetRefusesARunningRun(t *testing.T) {
	q, _, _ := newTestQueue(t, 1)
	mustAcquire(t, q, caller("running", 100))
	err := q.SetTarget(RunRef{Name: "running", Repo: "/repo"}, TargetLocal)
	if !errors.Is(err, ErrAlreadyStarted) {
		t.Errorf("SetTarget(running) = %v, want ErrAlreadyStarted", err)
	}
}

func TestSetTargetRefusesAnUnknownRunAndABadName(t *testing.T) {
	q, _, _ := newTestQueue(t, 1)
	if err := q.SetTarget(RunRef{Name: "ghost", Repo: "/repo"}, TargetLocal); !errors.Is(err, ErrNotQueued) {
		t.Errorf("SetTarget(ghost) = %v, want ErrNotQueued", err)
	}
	mustAcquire(t, q, caller("running", 100))
	startWaiting(t, q, caller("waiting", 200))
	if err := q.SetTarget(RunRef{Name: "waiting", Repo: "/repo"}, "tower-ci,m1-ci"); err == nil {
		t.Error("SetTarget with a comma succeeded")
	}
}
