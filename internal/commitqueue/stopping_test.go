package commitqueue

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// The dashboard shows a run as stopping from what Stop leaves in its control
// file, which must be there before the runner can act on the signal.
func TestStopSaysWhenAndFromWhereItWasAsked(t *testing.T) {
	q, _, clock := newTestQueue(t, 1)
	q.source = "the dashboard"
	runner := startStandIn(t)
	mustAcquire(t, q, caller("one", runner))
	ref := RunRef{Name: "one", Repo: "/repo"}
	if err := q.Skip(ref, "Lint"); err != nil {
		t.Fatal(err)
	}
	if _, err := q.Stop(ref.Name, ref.Repo); err != nil {
		t.Fatal(err)
	}
	ctl, err := q.ReadControl(ref)
	if err != nil || ctl.StopAt != clock.Now().UnixMilli() || ctl.StopBy != "the dashboard" || len(ctl.Skip) != 1 {
		t.Errorf("control = %+v, %v; want when, from where, and the skip kept", ctl, err)
	}
	// Back in line, its next attempt is not stopping.
	if _, err := q.TakeRequeue(ref); err != nil {
		t.Fatal(err)
	}
	if ctl, _ := q.ReadControl(ref); ctl.StopAt != 0 || ctl.StopBy != "" {
		t.Errorf("after a requeue: %+v", ctl)
	}
}

func TestARefusedStopLeavesNoTrace(t *testing.T) {
	q, _, _ := newTestQueue(t, 1)
	other := exec.Command("sleep", "30")
	if err := other.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = other.Process.Kill(); _ = other.Wait() })
	mustAcquire(t, q, caller("one", other.Process.Pid))
	if _, err := q.Stop("one", "/repo"); err == nil {
		t.Fatal("a process that is no runner was signalled")
	}
	if ctl, _ := q.ReadControl(RunRef{Name: "one", Repo: "/repo"}); ctl.StopAt != 0 {
		t.Errorf("control = %+v, want no stop", ctl)
	}
}

// startStandIn starts a process that Stop takes for a runner by its name, and
// that does nothing: `sleep`, through a link called commit-queue.
func startStandIn(t *testing.T) int {
	t.Helper()
	sleep, err := exec.LookPath("sleep")
	if err != nil {
		t.Skip("no sleep here: ", err)
	}
	link := filepath.Join(t.TempDir(), "commit-queue")
	if err := os.Symlink(sleep, link); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(link, "30")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	return cmd.Process.Pid
}
