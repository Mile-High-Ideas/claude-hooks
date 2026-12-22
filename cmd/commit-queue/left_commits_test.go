package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/milehighideas/claude-hooks/internal/commitqueue"
)

// A process table that cannot be read says nothing about a runner: its commit
// must be left alone, and its note kept for a later run.
func TestEndLeftCommitsDoesNothingWhenItCannotLook(t *testing.T) {
	q, err := commitqueue.New(commitqueue.Options{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	// This process stands in for a live runner and for its commit: ending
	// either would end the test.
	here := runnerID{PID: os.Getpid(), Started: "noon"}
	note := filepath.Join(commitsDir(q), "live.json")
	if err := writeRecord(note, commitRecord{Name: "live", Runner: here, Commit: here}); err != nil {
		t.Fatal(err)
	}
	previous := started
	t.Cleanup(func() { started = previous })
	started = func(int) (string, error) { return "", errors.New("ps: resource temporarily unavailable") }

	endLeftCommits(q, io.Discard)

	if _, err := os.Stat(note); err != nil {
		t.Errorf("the note of a run that could not be looked up is gone: %v", err)
	}
	ref := commitqueue.RunRef{Name: "new", Repo: "/repo"}
	recordCommit(q, ref, os.Getpid(), io.Discard)
	if entries, _ := os.ReadDir(commitsDir(q)); len(entries) != 1 {
		t.Errorf("a note without a known start was written: %v", entries)
	}
}
