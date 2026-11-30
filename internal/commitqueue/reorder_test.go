package commitqueue

import (
	"errors"
	"strings"
	"testing"
)

// waitingNames is the line, next first.
func waitingNames(t *testing.T, q *Queue) string {
	t.Helper()
	snap, err := q.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot() = %v", err)
	}
	var names []string
	for _, w := range snap.Waiting {
		names = append(names, w.Name)
	}
	return strings.Join(names, ",")
}

// waitingIDs maps each waiter's name to its ticket id.
func waitingIDs(t *testing.T, q *Queue) map[string]string {
	t.Helper()
	snap, err := q.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot() = %v", err)
	}
	ids := map[string]string{}
	for _, w := range snap.Waiting {
		ids[w.Name] = w.ID
	}
	return ids
}

// lineOfFour holds one slot with "a" and queues b, c, d, e behind it.
func lineOfFour(t *testing.T) (*Queue, map[string]<-chan Slot) {
	t.Helper()
	q, _, _ := newTestQueue(t, 1)
	mustAcquire(t, q, caller("a", 101))
	waiters := map[string]<-chan Slot{}
	for i, name := range []string{"b", "c", "d", "e"} {
		waiters[name] = startWaiting(t, q, caller(name, 102+i))
	}
	return q, waiters
}

func TestMove(t *testing.T) {
	tests := []struct {
		name     string
		who      string
		position int
		want     string
	}{
		{"to the front", "d", 1, "d,b,c,e"},
		{"to the back", "b", 4, "c,d,e,b"},
		{"past the end is the back", "c", 99, "b,d,e,c"},
		{"to its own place", "c", 2, "b,c,d,e"},
		{"one step back", "b", 2, "c,b,d,e"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q, _ := lineOfFour(t)
			if err := q.Move(tt.who, "/repo", tt.position); err != nil {
				t.Fatalf("Move = %v", err)
			}
			if got := waitingNames(t, q); got != tt.want {
				t.Errorf("line %s, want %s", got, tt.want)
			}
		})
	}
}

func TestMoveRefusesWhatIsNotWaiting(t *testing.T) {
	q, _ := lineOfFour(t)
	if err := q.Move("a", "/repo", 1); !errors.Is(err, ErrNotWaiting) {
		t.Errorf("moving the slot holder: %v, want ErrNotWaiting", err)
	}
	if err := q.Move("b", "/other-repo", 1); !errors.Is(err, ErrNotWaiting) {
		t.Errorf("moving a name from another repo: %v, want ErrNotWaiting", err)
	}
	if err := q.Move("b", "/repo", 0); err == nil {
		t.Error("position 0 should be refused")
	}
}

func TestReorderPutsTheGivenIDsFirst(t *testing.T) {
	q, _ := lineOfFour(t)
	ids := waitingIDs(t, q)

	// A stale page: it lists e and c, plus an id that has since left.
	if err := q.Reorder([]string{ids["e"], "00000000000000000001-1", ids["c"]}); err != nil {
		t.Fatalf("Reorder = %v", err)
	}

	if got := waitingNames(t, q); got != "e,c,b,d" {
		t.Errorf("line %s, want e,c,b,d", got)
	}
}

func TestMovedWaiterIsServedFirstAndKeepsItsArrival(t *testing.T) {
	q, waiters := lineOfFour(t)
	before, err := q.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	arrived := map[string]int64{}
	for _, w := range before.Waiting {
		arrived[w.Name] = w.Arrived()
	}

	if err := q.Move("e", "/repo", 1); err != nil {
		t.Fatal(err)
	}
	after, err := q.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range after.Waiting {
		if w.Arrived() != arrived[w.Name] {
			t.Errorf("%s arrived %d, was %d", w.Name, w.Arrived(), arrived[w.Name])
		}
	}

	if _, err := q.Release("a", "/repo"); err != nil {
		t.Fatal(err)
	}
	receive(t, waiters["e"], "e")
	if got := holders(t, q); len(got) != 1 || got[0] != "e" {
		t.Fatalf("holders = %v, want [e]", got)
	}
}
