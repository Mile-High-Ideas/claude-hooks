//go:build !windows

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// rendezvousSuite starts, marks itself started and waits for other to start
// too, so it only passes when both run at the same time. It writes its slot
// number to <dir>/<name>.slot.
func rendezvousSuite(dir, name, other string) E2ESuite {
	script := `echo "$E2E_SLOT" > "$1/$2.slot"; touch "$1/$2.started"; ` +
		`while [ ! -e "$1/$3.started" ]; do sleep 0.05; done`
	return E2ESuite{
		Name:           name,
		Paths:          []string{"apps/" + name},
		Command:        "sh",
		Args:           []string{"-c", script, "sh", dir, name, other},
		TimeoutSeconds: 2,
	}
}

func TestCheckE2EParallel(t *testing.T) {
	tests := []struct {
		name            string
		parallel        bool
		slots           int
		lockWaitSeconds int
		wantErr         []string
		wantSlots       []string
	}{
		{"parallel suites overlap, each in its own slot", true, 2, 0, nil, []string{"1", "2"}},
		{"sequential suites never overlap: web waits for mobile, which has not started", false, 2, 0, []string{"web: timed out"}, nil},
		{"parallel with too few slots waits out the shared budget", true, 1, 1, []string{"past this check's lock wait"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			config := E2EConfig{
				LockFile:        filepath.Join(dir, "e2e.lock"),
				Slots:           tt.slots,
				LockWaitSeconds: tt.lockWaitSeconds,
				Parallel:        tt.parallel,
				Suites:          []E2ESuite{rendezvousSuite(dir, "web", "mobile"), rendezvousSuite(dir, "mobile", "web")},
			}

			err := checkE2E(&bytes.Buffer{}, []string{"apps/web/a.ts", "apps/mobile/b.ts"}, false, config)

			if len(tt.wantErr) == 0 && err != nil {
				t.Fatalf("expected both suites to pass, got %v", err)
			}
			for _, want := range tt.wantErr {
				if err == nil || !strings.Contains(err.Error(), want) {
					t.Errorf("expected an error containing %q, got %v", want, err)
				}
			}
			if tt.wantSlots != nil {
				var slots []string
				for _, name := range []string{"web", "mobile"} {
					data, readErr := os.ReadFile(filepath.Join(dir, name+".slot"))
					if readErr != nil {
						t.Fatalf("read %s slot: %v", name, readErr)
					}
					slots = append(slots, strings.TrimSpace(string(data)))
				}
				slices.Sort(slots)
				if !slices.Equal(slots, tt.wantSlots) {
					t.Errorf("slots = %v, want %v", slots, tt.wantSlots)
				}
			}
		})
	}
}

func TestCheckE2EParallelReportsFailuresInConfigOrder(t *testing.T) {
	config := E2EConfig{
		LockFile: filepath.Join(t.TempDir(), "e2e.lock"),
		Slots:    3,
		Parallel: true,
		Suites: []E2ESuite{
			{Name: "first", Paths: []string{"apps"}, Command: "sh", Args: []string{"-c", "sleep 0.3; exit 1"}},
			{Name: "second", Paths: []string{"apps"}, Command: "true"},
			{Name: "third", Paths: []string{"apps"}, Command: "false"},
		},
	}

	err := checkE2E(&bytes.Buffer{}, []string{"apps/a.ts"}, false, config)

	if err == nil {
		t.Fatal("expected first and third to fail")
	}
	msg := err.Error()
	first, third := strings.Index(msg, "first:"), strings.Index(msg, "third:")
	if first < 0 || third < 0 || first > third || strings.Contains(msg, "second:") {
		t.Errorf("expected first then third, and not second, got:\n%s", msg)
	}
}
