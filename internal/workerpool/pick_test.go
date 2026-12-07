package workerpool

import (
	"strings"
	"testing"
)

func worker(name, os string, slots int, caps ...string) Worker {
	return Worker{Name: name, Host: name, Label: name, Slots: slots, OS: os, Capabilities: caps, Root: DefaultRoot}
}

func up(w Worker, held int, cpus int, load float64) Status {
	return Status{Worker: w, Reachable: true, Held: held, CPUs: cpus, Load1: load}
}

func down(w Worker) Status {
	return Status{Worker: w, Error: "no answer within 4s"}
}

func TestPick(t *testing.T) {
	tower := worker("tower-ci", "linux", 2, "android-e2e")
	m1 := worker("m1-ci", "macos", 2, "ios-e2e")
	pi := worker("pi", "linux", 1, "light")
	off := false
	disabled := worker("old", "linux", 4)
	disabled.Enabled = &off

	cases := []struct {
		name       string
		statuses   []Status
		needs      []string
		prefer     []string
		want       string // worker name, or "" for local
		wantReason string
	}{
		{
			name:       "least held share wins",
			statuses:   []Status{up(tower, 1, 14, 3), up(m1, 0, 10, 1)},
			want:       "m1-ci",
			wantReason: "m1-ci 2 of 2 slots free",
		},
		{
			name:     "workers file order breaks a tie",
			statuses: []Status{up(tower, 0, 14, 0), up(m1, 0, 10, 0)},
			want:     "tower-ci",
		},
		{
			name:     "load per CPU breaks an equal share",
			statuses: []Status{up(tower, 1, 14, 14), up(m1, 1, 10, 2)},
			want:     "m1-ci",
		},
		{
			name:     "prefer beats a lower share",
			statuses: []Status{up(tower, 1, 14, 3), up(m1, 0, 10, 0)},
			prefer:   []string{"android-e2e"},
			want:     "tower-ci",
		},
		{
			name:     "needs filter out a worker",
			statuses: []Status{up(tower, 1, 14, 3), up(m1, 0, 10, 0)},
			needs:    []string{"linux"},
			want:     "tower-ci",
		},
		{
			name:     "a full preferred worker loses to a free one",
			statuses: []Status{up(tower, 2, 14, 3), up(m1, 0, 10, 0)},
			prefer:   []string{"android-e2e"},
			want:     "m1-ci",
		},
		{
			name:       "unreachable and busy fall back to local",
			statuses:   []Status{down(tower), up(m1, 2, 10, 0)},
			wantReason: "tower-ci unreachable; busy: m1-ci 2/2",
		},
		{
			name:       "nobody has the needs",
			statuses:   []Status{up(tower, 0, 14, 0), up(pi, 0, 4, 0)},
			needs:      []string{"ios-e2e"},
			wantReason: "no enabled worker has ios-e2e",
		},
		{
			name:       "disabled workers are skipped",
			statuses:   []Status{up(disabled, 0, 32, 0)},
			wantReason: "no enabled worker",
		},
		{
			name:       "empty pool",
			wantReason: "no enabled worker",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Pick(tc.statuses, tc.needs, tc.prefer)
			name := ""
			if got.Worker != nil {
				name = got.Worker.Name
			}
			if name != tc.want {
				t.Errorf("Pick() = %q (%s), want %q", name, got.Reason, tc.want)
			}
			if got.Local() != (tc.want == "") {
				t.Errorf("Local() = %v with worker %q", got.Local(), name)
			}
			if tc.wantReason != "" && !strings.Contains(got.Reason, tc.wantReason) {
				t.Errorf("Reason = %q, want it to contain %q", got.Reason, tc.wantReason)
			}
		})
	}
}

func TestFreeNeverGoesNegative(t *testing.T) {
	st := up(worker("w", "linux", 2), 3, 4, 0)
	if st.Free() != 0 {
		t.Errorf("Free() = %d with 3 of 2 held, want 0", st.Free())
	}
}

func TestPickOrQueue(t *testing.T) {
	tower := worker("tower-ci", "linux", 2, "android-e2e")
	m1 := worker("m1-ci", "macos", 1)
	// All busy, both full: the lower load per CPU wins, and the run waits there.
	got := PickOrQueue([]Status{up(tower, 2, 14, 30), up(m1, 1, 10, 1)}, nil, nil)
	if got.Local() || got.Worker.Name != "m1-ci" {
		t.Fatalf("PickOrQueue = %+v, want the less loaded m1-ci", got)
	}
	if !strings.Contains(got.Reason, "waiting for a slot there") {
		t.Errorf("Reason = %q", got.Reason)
	}
	// A free worker is picked as Pick would.
	if got := PickOrQueue([]Status{up(tower, 1, 14, 0)}, nil, nil); got.Local() || got.Free != 1 {
		t.Errorf("PickOrQueue with a free slot = %+v", got)
	}
	// Nobody reachable: local.
	if got := PickOrQueue([]Status{down(tower)}, nil, nil); !got.Local() {
		t.Errorf("PickOrQueue with nobody reachable = %+v, want local", got)
	}
}
