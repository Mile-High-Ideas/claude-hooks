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
