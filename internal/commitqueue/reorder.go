package commitqueue

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// ErrNotWaiting is returned when a reorder names a run that holds no ticket.
var ErrNotWaiting = errors.New("commitqueue: no such waiter")

// Reorder puts the waiters with these ticket ids first, in this order. Every
// other waiter keeps its place behind them, in the order it had. Ids that no
// longer wait (served or gone since the caller looked) are ignored.
//
// The order lives in each ticket's queuedAt, which every waiter, old binaries
// included, sorts by. Reorder hands the existing queuedAt values out again in
// the new order, so the line keeps the same times and only who holds which
// changes. EnqueuedAt keeps each ticket's real arrival for display.
func (q *Queue) Reorder(ids []string) error {
	return q.withLock(func() error {
		current, err := q.tickets()
		if err != nil {
			return err
		}
		ordered := reorderTickets(current, ids)
		return q.restamp(current, ordered)
	})
}

// Move puts the waiter name in repo at 1-based position (1 is next), or last
// when position is past the end.
func (q *Queue) Move(name, repo string, position int) error {
	if position < 1 {
		return fmt.Errorf("commitqueue: position must be 1 or more, got %d", position)
	}
	return q.withLock(func() error {
		current, err := q.tickets()
		if err != nil {
			return err
		}
		index := -1
		for i, t := range current {
			if t.Name == name && t.Repo == repo {
				index = i
			}
		}
		if index < 0 {
			return fmt.Errorf("%w: %s", ErrNotWaiting, name)
		}
		ids := make([]string, 0, len(current))
		for i, t := range current {
			if i != index {
				ids = append(ids, t.ID)
			}
		}
		at := min(position-1, len(ids))
		ids = append(ids[:at], append([]string{current[index].ID}, ids[at:]...)...)
		return q.restamp(current, reorderTickets(current, ids))
	})
}

// reorderTickets returns current with the tickets named by ids first, in that
// order, then the rest in their current order.
func reorderTickets(current []Ticket, ids []string) []Ticket {
	byID := make(map[string]Ticket, len(current))
	for _, t := range current {
		byID[t.ID] = t
	}
	placed := make(map[string]bool, len(ids))
	ordered := make([]Ticket, 0, len(current))
	for _, id := range ids {
		if t, ok := byID[id]; ok && !placed[id] {
			ordered = append(ordered, t)
			placed[id] = true
		}
	}
	for _, t := range current {
		if !placed[t.ID] {
			ordered = append(ordered, t)
		}
	}
	return ordered
}

// restamp gives ordered the queuedAt values of current, oldest first, so the
// line sorts as ordered. Values are made strictly increasing, since ties fall
// back to the id. Only tickets whose value changes are rewritten.
func (q *Queue) restamp(current, ordered []Ticket) error {
	for i, t := range ordered {
		stamp := current[i].QueuedAt
		if i > 0 && stamp <= ordered[i-1].QueuedAt {
			stamp = ordered[i-1].QueuedAt + 1
		}
		if stamp == t.QueuedAt {
			continue
		}
		if t.EnqueuedAt == 0 {
			t.EnqueuedAt = t.QueuedAt
		}
		t.QueuedAt = stamp
		ordered[i] = t
		if err := replaceJSON(q.ticketPath(t.ID), t); err != nil {
			return err
		}
	}
	return nil
}

// replaceJSON overwrites path with v through a rename, so a reader never sees
// a half-written file. The temp file is not *.json, so listings skip it.
func replaceJSON(path string, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("commitqueue: encode %s: %w", filepath.Base(path), err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("commitqueue: write %s: %w", filepath.Base(tmp), err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("commitqueue: replace %s: %w", filepath.Base(path), err)
	}
	return nil
}
