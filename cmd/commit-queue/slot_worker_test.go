package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/milehighideas/claude-hooks/internal/commitqueue"
)

func TestSlotWorkerReadsTheRunsWhereFile(t *testing.T) {
	state := t.TempDir()
	repo := "/repos/camcoapp/.git"
	runs := filepath.Join(state, "runs", commitqueue.RepoKey(repo))
	if err := os.MkdirAll(runs, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, body string, at time.Time) {
		t.Helper()
		path := filepath.Join(runs, name+".where.json")
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	started := time.Now().Add(-time.Minute)
	write("on-tower", `{"location":"remote","runner":"tower-ci","label":"Tower"}`, started.Add(time.Second))
	write("here", `{"location":"local","runner":"","label":"Local"}`, started.Add(time.Second))
	write("stale", `{"location":"remote","runner":"m1-ci","label":"M1"}`, started.Add(-time.Hour))

	workerOf := slotWorker(state)
	for name, want := range map[string]string{"on-tower": "tower-ci", "here": "", "stale": "", "none-yet": ""} {
		got := workerOf(commitqueue.Slot{Name: name, Repo: repo, StartedAt: started.UnixNano()})
		if got != want {
			t.Errorf("slotWorker(%s) = %q, want %q", name, got, want)
		}
	}
}
