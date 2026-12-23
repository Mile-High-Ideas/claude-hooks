package workerpool

import (
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestReachabilityRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), ReachabilityFile)
	now := time.Unix(1_800_000_000, 0)
	statuses := []Status{
		up(worker("tower-ci", "linux", 2), 0, 14, 1),
		down(worker("m1-ci", "macos", 1)),
	}
	if err := WriteReachability(path, statuses, now); err != nil {
		t.Fatalf("WriteReachability() = %v", err)
	}
	if got := Unreachable(path, now.Add(time.Minute)); !reflect.DeepEqual(got, map[string]bool{"m1-ci": true}) {
		t.Errorf("Unreachable() = %v, want m1-ci", got)
	}
	if got := Unreachable(path, now.Add(ReachabilityTTL+time.Second)); len(got) != 0 {
		t.Errorf("Unreachable() after the TTL = %v, want none", got)
	}
}

func TestUnreachableWithoutAFile(t *testing.T) {
	if got := Unreachable(filepath.Join(t.TempDir(), "missing.json"), time.Now()); len(got) != 0 {
		t.Errorf("Unreachable(missing) = %v, want none", got)
	}
}

func TestRecordedStatusesKeepHeldSlots(t *testing.T) {
	path := filepath.Join(t.TempDir(), ReachabilityFile)
	now := time.Unix(1_800_000_000, 0)
	statuses := []Status{
		up(worker("tower-ci", "linux", 2), 2, 14, 1),
		down(worker("m1-ci", "macos", 1)),
	}
	if err := WriteReachability(path, statuses, now); err != nil {
		t.Fatalf("WriteReachability() = %v", err)
	}
	want := map[string]Recorded{"tower-ci": {Reachable: true, Held: 2}, "m1-ci": {}}
	if got := RecordedStatuses(path, now.Add(time.Minute)); !reflect.DeepEqual(got, want) {
		t.Errorf("RecordedStatuses() = %+v, want %+v", got, want)
	}
	if got := RecordedStatuses(path, now.Add(ReachabilityTTL+time.Second)); len(got) != 0 {
		t.Errorf("RecordedStatuses() after the TTL = %+v, want none", got)
	}
	if got := RecordedStatuses(filepath.Join(t.TempDir(), "missing.json"), now); len(got) != 0 {
		t.Errorf("RecordedStatuses(missing) = %+v, want none", got)
	}
}

func TestOneMissedProbeIsNotDown(t *testing.T) {
	path := filepath.Join(t.TempDir(), ReachabilityFile)
	now := time.Unix(1_800_000_000, 0)
	tower := worker("tower-ci", "linux", 2)
	steps := []struct {
		name   string
		status Status
		after  time.Duration
		want   Recorded
	}{
		{"answers", up(tower, 1, 14, 1), 0, Recorded{Reachable: true, Held: 1}},
		{"one miss keeps the last answer", down(tower), 20 * time.Second, Recorded{Reachable: true, Held: 1}},
		{"a second miss is down", down(tower), 40 * time.Second, Recorded{}},
		{"still down", down(tower), time.Minute, Recorded{}},
		{"one answer is up again", up(tower, 0, 14, 1), 80 * time.Second, Recorded{Reachable: true}},
		{"a miss long after the last answer is down", down(tower), 10 * time.Minute, Recorded{}},
	}
	for _, step := range steps {
		at := now.Add(step.after)
		if err := WriteReachability(path, []Status{step.status}, at); err != nil {
			t.Fatal(err)
		}
		if got := RecordedStatuses(path, at)["tower-ci"]; got != step.want {
			t.Errorf("%s: recorded %+v, want %+v", step.name, got, step.want)
		}
		if got := Unreachable(path, at)["tower-ci"]; got == step.want.Reachable {
			t.Errorf("%s: unreachable = %v", step.name, got)
		}
	}
}

// One run's finding counts at once, and leaves the other workers' records alone.
func TestRecordProbeKeepsTheOthers(t *testing.T) {
	path := filepath.Join(t.TempDir(), ReachabilityFile)
	now := time.Now()
	tower, m1 := Worker{Name: "tower-ci"}, Worker{Name: "m1-ci"}
	if err := WriteReachability(path, []Status{{Worker: tower, Reachable: true, Held: 1}, {Worker: m1, Reachable: true}}, now); err != nil {
		t.Fatal(err)
	}
	if err := RecordProbe(path, Status{Worker: m1, Error: "ssh m1-ci: exit status 255"}, now); err != nil {
		t.Fatal(err)
	}
	if down := Unreachable(path, now); !down["m1-ci"] || down["tower-ci"] {
		t.Errorf("down = %v, want m1-ci only", down)
	}
	// It is used again from its first answer.
	if err := WriteReachability(path, []Status{{Worker: tower, Reachable: true}, {Worker: m1, Reachable: true}}, now); err != nil {
		t.Fatal(err)
	}
	if down := Unreachable(path, now); len(down) != 0 {
		t.Errorf("down = %v after it answered, want none", down)
	}
}
