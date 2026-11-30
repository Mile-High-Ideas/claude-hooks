package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/milehighideas/claude-hooks/internal/commitqueue"
)

// queueTickets writes a waiting ticket for each name, in order, for the repo
// in the working directory, owned by this process.
func queueTickets(t *testing.T, names ...string) {
	t.Helper()
	queueTicketsOwnedBy(t, os.Getpid(), names...)
}

// queueTicketsOwnedBy is queueTickets with the tickets owned by pid.
func queueTicketsOwnedBy(t *testing.T, pid int, names ...string) {
	t.Helper()
	q, _, repo, err := openQueue(".", 0)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(q.Dir(), "tickets")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for i, name := range names {
		ticket := commitqueue.Ticket{
			ID:       fmt.Sprintf("%020d-%d", 1_000+i, pid),
			Name:     name,
			Repo:     repo.CommonDir,
			PID:      pid,
			QueuedAt: int64(1_000 + i),
		}
		data, err := json.Marshal(ticket)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, ticket.ID+".json"), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestMoveAndBumpReorderTheLine(t *testing.T) {
	isolate(t)
	chdir(t, newRepo(t))
	queueTickets(t, "first", "second", "third")

	var out, errOut bytes.Buffer
	if code := dispatch([]string{"bump", "third"}, &out, &errOut); code != 0 {
		t.Fatalf("bump exited %d: %s", code, errOut.String())
	}
	if code := dispatch([]string{"move", "first", "3"}, &out, &errOut); code != 0 {
		t.Fatalf("move exited %d: %s", code, errOut.String())
	}

	var status bytes.Buffer
	if code := dispatch([]string{"status"}, &status, &errOut); code != 0 {
		t.Fatalf("status exited %d", code)
	}
	third := strings.Index(status.String(), "third")
	second := strings.Index(status.String(), "second")
	first := strings.Index(status.String(), "first")
	if third < 0 || third > second || second > first {
		t.Errorf("want third, second, first:\n%s", status.String())
	}
}

func TestMoveRejectsABadPosition(t *testing.T) {
	isolate(t)
	chdir(t, newRepo(t))
	queueTickets(t, "only")
	var out, errOut bytes.Buffer
	if code := dispatch([]string{"move", "only", "zero"}, &out, &errOut); code != 2 {
		t.Errorf("exit %d, want 2", code)
	}
	if code := dispatch([]string{"move", "missing", "1"}, &out, &errOut); code != 1 {
		t.Errorf("moving a name that is not waiting: exit %d, want 1", code)
	}
}
