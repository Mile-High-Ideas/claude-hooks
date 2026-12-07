package queuedash

import (
	"reflect"
	"testing"
)

func TestBuildDevices(t *testing.T) {
	workers := []WorkerDevice{
		{Name: "tower-ci", Label: "Tower", Slots: 2},
		{Name: "m1-ci", Label: "M1", Slots: 1},
	}
	tests := []struct {
		name    string
		slots   []QueueSlot
		workers []WorkerDevice
		want    []DeviceView
	}{
		{
			name: "this machine's numbered slots and the runs handed to each worker",
			slots: []QueueSlot{
				{Slot: 1, Owner: "a"},
				{Slot: 0, Owner: "b", Worker: "Tower"},
				{Slot: 0, Owner: "c", Worker: "M1"},
			},
			workers: workers,
			want: []DeviceView{
				{Name: "local", Label: "M4", Used: 1, Slots: 2},
				{Name: "tower-ci", Label: "Tower", Used: 1, Slots: 2},
				{Name: "m1-ci", Label: "M1", Used: 1, Slots: 1},
			},
		},
		{
			// Runs that kept this machine's slot while checking on Tower, and
			// other repositories' runs, show only in the worker's probe.
			name:  "a probe that found more held than the queue handed over",
			slots: []QueueSlot{{Slot: 1, Owner: "a"}, {Slot: 2, Owner: "b"}},
			workers: []WorkerDevice{
				{Name: "tower-ci", Label: "Tower", Slots: 2, Probed: true, Held: 2},
				{Name: "m1-ci", Label: "M1", Slots: 1, Probed: true},
			},
			want: []DeviceView{
				{Name: "local", Label: "M4", Used: 2, Slots: 2},
				{Name: "tower-ci", Label: "Tower", Used: 2, Slots: 2},
				{Name: "m1-ci", Label: "M1", Used: 0, Slots: 1},
			},
		},
		{
			name:  "a probe older than a run the queue just handed over",
			slots: []QueueSlot{{Slot: 0, Owner: "c", Worker: "M1"}},
			workers: []WorkerDevice{
				{Name: "m1-ci", Label: "M1", Slots: 1, Probed: true, Held: 0},
			},
			want: []DeviceView{
				{Name: "local", Label: "M4", Used: 0, Slots: 2},
				{Name: "m1-ci", Label: "M1", Used: 1, Slots: 1},
			},
		},
		{
			name:    "a worker the probe could not reach",
			workers: []WorkerDevice{{Name: "m1-ci", Label: "M1", Slots: 1, Probed: true, Down: true, Held: 1}},
			want: []DeviceView{
				{Name: "local", Label: "M4", Used: 0, Slots: 2},
				{Name: "m1-ci", Label: "M1", Used: 0, Slots: 1, Down: true},
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := buildDevices("M4", 2, tc.slots, tc.workers)
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("buildDevices() = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestDashboardDevicesWithoutWorkers(t *testing.T) {
	d := &Dashboard{slotCount: 2}
	if got := d.currentDevices(nil); len(got) != 0 {
		t.Errorf("devices without SetDevices = %+v, want none", got)
	}
	d.SetDevices(func() (string, []WorkerDevice) { return "M4", nil })
	if got := d.currentDevices(nil); len(got) != 0 {
		t.Errorf("devices without workers = %+v, want none", got)
	}
}
