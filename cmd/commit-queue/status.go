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
	Where   *queuedash.Where   `json:"where"`
	E2ESkip *queuedash.E2ESkip `json:"e2eSkip,omitempty"`
	E2EAsk  *queuedash.E2EAsk  `json:"e2eAsk,omitempty"`
}

// statusTicket is a waiter and where it ran last time, if it was
// requeued; null for one that has not run yet.
type statusTicket struct {
	commitqueue.Ticket
	Where   *queuedash.Where   `json:"where"`
	E2ESkip *queuedash.E2ESkip `json:"e2eSkip,omitempty"`
	E2EAsk  *queuedash.E2EAsk  `json:"e2eAsk,omitempty"`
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

// addE2E adds which e2e suites of each run in the report are skipped, and which
// someone asked for.
func (r *statusReport) addE2E(q *commitqueue.Queue, now time.Time) {
	runs := queuedash.NewCollector(q, nil, nil)
	for i, s := range r.Held {
		r.Held[i].E2ESkip, r.Held[i].E2EAsk = runs.E2ERequestsOf(commitqueue.RepoKey(s.Repo), s.Name, true, now)
	}
	for i, t := range r.Waiting {
		r.Waiting[i].E2ESkip, r.Waiting[i].E2EAsk = runs.E2ERequestsOf(commitqueue.RepoKey(t.Repo), t.Name, false, now)
	}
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
		say(out, "  %-6s  %-28s %-24s %s%s%s\n", slotTag(s.Slot), s.Name, commitqueue.RepoLabel(s.Repo), roundDur(now.Sub(time.Unix(0, s.StartedAt))), whereTag(s.Where), e2eNote(s.E2ESkip, s.E2EAsk))
	}
	for i, t := range report.Waiting {
		say(out, "  #%-5d %-28s %-24s waiting %s%s%s%s\n", i+1, t.Name, commitqueue.RepoLabel(t.Repo), roundDur(now.Sub(time.Unix(0, t.Arrived()))), whereTag(t.Where), e2eNote(t.E2ESkip, t.E2EAsk), holdNote(t.Ticket))
	}
	say(out, "%s%s\n", versionPrefix, report.Version)
}

// e2eNote is " · Android e2e skipped", " · iOS e2e asked for", both, or empty.
func e2eNote(skip *queuedash.E2ESkip, ask *queuedash.E2EAsk) string {
	note := ""
	if skip != nil {
		note += " · " + skip.Text
	}
	if ask != nil {
		note += " · " + ask.Text
	}
	return note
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
