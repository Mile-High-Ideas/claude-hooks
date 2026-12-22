package main

import (
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"time"

	"github.com/milehighideas/claude-hooks/internal/buildinfo"
	"github.com/milehighideas/claude-hooks/internal/commitqueue"
	"github.com/milehighideas/claude-hooks/internal/queuedash"
)

// whereLookup finds where a run's checks ran, by run name and repository
// (its common dir, as the queue records it); nil when nothing is recorded.
type whereLookup func(name, repo string) *queuedash.Where

// whereReader reads runs' where files from q's runs directory.
func whereReader(q *commitqueue.Queue) whereLookup {
	return func(name, repo string) *queuedash.Where {
		dir := runsDir(q, repoInfo{Key: commitqueue.RepoKey(repo)})
		return queuedash.ReadWhere(queuedash.WhereFile(dir, name))
	}
}

// statusSlot is a held slot and where its checks run. A holder that
// recorded nothing runs here (queuedash.AssumedLocal).
type statusSlot struct {
	commitqueue.Slot
	Where *queuedash.Where `json:"where"`
}

// statusTicket is a waiter and where it ran last time, if it was
// requeued; null for one that has not run yet.
type statusTicket struct {
	commitqueue.Ticket
	Where *queuedash.Where `json:"where"`
}

// statusReport is what `commit-queue status` prints, as text or JSON.
type statusReport struct {
	Version string         `json:"version"`
	Dir     string         `json:"dir"`
	Slots   int            `json:"slots"`
	Held    []statusSlot   `json:"held"`
	Waiting []statusTicket `json:"waiting"`
}

// buildStatusReport pairs each holder and waiter in snap with where its
// checks run.
func buildStatusReport(dir string, snap commitqueue.Snapshot, whereOf whereLookup) statusReport {
	report := statusReport{
		Version: buildinfo.Version(),
		Dir:     dir,
		Slots:   snap.Slots,
		Held:    make([]statusSlot, 0, len(snap.Held)),
		Waiting: make([]statusTicket, 0, len(snap.Waiting)),
	}
	for _, s := range snap.Held {
		report.Held = append(report.Held, statusSlot{Slot: s, Where: queuedash.EffectiveWhere(whereOf(s.Name, s.Repo))})
	}
	for _, t := range snap.Waiting {
		report.Waiting = append(report.Waiting, statusTicket{Ticket: t, Where: whereOf(t.Name, t.Repo)})
	}
	return report
}

// writeStatusJSON prints the report as indented JSON.
func writeStatusJSON(out io.Writer, report statusReport) error {
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	if err := enc.Encode(report); err != nil {
		return fmt.Errorf("encode status: %w", err)
	}
	return nil
}

// writeStatusText prints holders, then waiters in serving order, each line
// ending with where its checks run, then this binary's version.
func writeStatusText(out io.Writer, report statusReport, now time.Time) {
	local, remote := 0, 0
	for _, s := range report.Held {
		if s.Remote() {
			remote++
		} else {
			local++
		}
	}
	onWorkers := ""
	if remote > 0 {
		onWorkers = " · " + strconv.Itoa(remote) + " on workers"
	}
	say(out, "%d of %d slots held%s · %d waiting · %s\n", local, report.Slots, onWorkers, len(report.Waiting), report.Dir)
	for _, s := range report.Held {
		say(out, "  %-6s  %-28s %-24s %s%s\n", slotTag(s.Slot), s.Name, commitqueue.RepoLabel(s.Repo), roundDur(now.Sub(time.Unix(0, s.StartedAt))), whereTag(s.Where))
	}
	for i, t := range report.Waiting {
		say(out, "  #%-5d %-28s %-24s waiting %s%s%s\n", i+1, t.Name, commitqueue.RepoLabel(t.Repo), roundDur(now.Sub(time.Unix(0, t.Arrived()))), whereTag(t.Where), holdNote(t.Ticket))
	}
	say(out, "%s%s\n", versionPrefix, report.Version)
}

// holdNote says that a waiter is on hold, and what lets it go on.
func holdNote(t commitqueue.Ticket) string {
	if t.HeldAt == 0 {
		return ""
	}
	return " · on hold, will not run until: commit-queue resume " + t.Name
}

// slotTag is "slot-1" for a numbered slot and "remote" for a run handed
// off to a worker.
func slotTag(s commitqueue.Slot) string {
	if s.Remote() {
		return "remote"
	}
	return "slot-" + strconv.Itoa(s.Number)
}

// whereTag is " [Tower]" for a run whose checks ran on Tower, and empty
// when where they ran is unknown (a waiter that has not run yet).
func whereTag(w *queuedash.Where) string {
	if w == nil || w.Label == "" {
		return ""
	}
	return " [" + w.Label + "]"
}
