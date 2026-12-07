package workerpool

import (
	"reflect"
	"strings"
	"testing"
)

func TestLoadPoolReadsTheLocalLabel(t *testing.T) {
	pool, err := LoadPool(writeWorkers(t, `{"localLabel":" M4 ","workers":[
		{"name":"tower-ci","host":"tower-ci","label":"Tower","slots":2,"os":"linux"}]}`))
	if err != nil {
		t.Fatalf("LoadPool() = %v", err)
	}
	if pool.LocalLabel != "M4" || len(pool.Workers) != 1 {
		t.Errorf("pool = %+v, want label M4 and one worker", pool)
	}
	pool, err = LoadPool(writeWorkers(t, `{"workers":[]}`))
	if err != nil || pool.LocalLabel != DefaultLocalLabel {
		t.Errorf("pool = %+v, %v; want the default local label", pool, err)
	}
}

func TestTargetsListAutoLocalThenEnabledWorkers(t *testing.T) {
	off := false
	old := worker("old", "linux", 1)
	old.Enabled = &off
	tower := worker("tower-ci", "linux", 2)
	tower.Label = "Tower"
	pool := Pool{LocalLabel: "M4", Workers: []Worker{tower, old, worker("m1-ci", "macos", 1)}}
	want := []Target{
		{Value: "", Label: "Auto"},
		{Value: "local", Label: "M4"},
		{Value: "tower-ci", Label: "Tower"},
		{Value: "m1-ci", Label: "m1-ci"},
	}
	if got := pool.Targets(); !reflect.DeepEqual(got, want) {
		t.Errorf("Targets() = %+v, want %+v", got, want)
	}
	for value, want := range map[string]bool{"": true, "auto": true, "local": true, "tower-ci": true, "old": false, "nope": false} {
		if got := pool.HasTarget(value); got != want {
			t.Errorf("HasTarget(%q) = %v, want %v", value, got, want)
		}
	}
	if w, ok := pool.Find("m1-ci"); !ok || w.OS != "macos" {
		t.Errorf("Find(m1-ci) = %+v, %v", w, ok)
	}
	if _, ok := pool.Find("nope"); ok {
		t.Error("Find(nope) found a worker")
	}
}

func TestPickOnly(t *testing.T) {
	m1 := worker("m1-ci", "macos", 1)
	off := false
	disabled := worker("old", "linux", 1)
	disabled.Enabled = &off

	got, err := PickOnly(up(m1, 0, 10, 1))
	if err != nil || got.Worker == nil || got.Worker.Name != "m1-ci" || !strings.Contains(got.Reason, "forced: m1-ci, 1 of 1") {
		t.Errorf("PickOnly(free) = %+v, %v", got, err)
	}
	got, err = PickOnly(up(m1, 1, 10, 9))
	if err != nil || got.Worker == nil || !strings.Contains(got.Reason, "waiting for a slot there") {
		t.Errorf("PickOnly(busy) = %+v, %v; want it chosen anyway", got, err)
	}
	if _, err := PickOnly(down(m1)); err == nil || !strings.Contains(err.Error(), "unreachable") {
		t.Errorf("PickOnly(unreachable) = %v, want an error", err)
	}
	if _, err := PickOnly(up(disabled, 0, 4, 0)); err == nil || !strings.Contains(err.Error(), "disabled") {
		t.Errorf("PickOnly(disabled) = %v, want an error", err)
	}
}
