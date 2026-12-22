package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/milehighideas/claude-hooks/internal/commitqueue"
)

func TestStatusAndWaitSayWhoIsOnHold(t *testing.T) {
	isolate(t)
	repo := newRepo(t)
	chdir(t, repo)
	q, _, info, err := openQueue(repo, 0)
	if err != nil {
		t.Fatal(err)
	}
	snap := commitqueue.Snapshot{Slots: 2, Waiting: []commitqueue.Ticket{{Name: "parked", Repo: "/repo", HeldAt: 1}, {Name: "next", Repo: "/repo"}}}
	var out bytes.Buffer
	writeStatusText(&out, buildStatusReport("/state", snap, noWhere), time.Now())
	lines := strings.Split(out.String(), "\n")
	if line := lineWith(lines, "parked"); !strings.HasSuffix(line, "commit-queue resume parked") {
		t.Errorf("status line %q does not say how to resume", line)
	}
	if line := lineWith(lines, "next"); strings.Contains(line, "hold") {
		t.Errorf("status line %q", line)
	}

	done := make(chan error, 1)
	waiting := make(chan struct{})
	go func() {
		_, err := q.Acquire(context.Background(), commitqueue.Caller{Name: "issue-1", Repo: info.CommonDir, Hold: true}, func(int) { close(waiting) }, nil)
		done <- err
	}()
	<-waiting
	var note bytes.Buffer
	told := map[string]bool{}
	sayHeld(&note, q, info, false, told)
	sayHeld(&note, q, info, false, told)
	if got := strings.Count(note.String(), "commit-queue resume issue-1"); got != 1 {
		t.Errorf("wait named the held run %d times, want once: %q", got, note.String())
	}
	var errOut bytes.Buffer
	if code := dispatch([]string{"resume", "issue-1"}, &out, &errOut); code != 0 {
		t.Fatalf("resume exited %d: %s", code, errOut.String())
	}
	if err := <-done; err != nil {
		t.Errorf("after resume: %v", err)
	}
}
