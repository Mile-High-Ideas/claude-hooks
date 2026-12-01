package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/milehighideas/claude-hooks/internal/commitqueue"
	"github.com/milehighideas/claude-hooks/internal/queuedash"
)

// acquireSlot blocks until name holds a slot, then exits leaving it held for
// ownerPID (the caller's shell by default) until `release` or until that
// process exits. It is for work that is not a single git commit.
func acquireSlot(name string, ownerPID, slotsFlag int, out io.Writer) int {
	if err := validName(name); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	q, _, repo, err := openQueue(".", slotsFlag)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if ownerPID <= 0 {
		ownerPID = os.Getppid()
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	caller := commitqueue.Caller{Name: name, Repo: repo.CommonDir, PID: ownerPID}
	slot, err := q.Acquire(ctx, caller,
		func(position int) { say(out, "[commit-queue] %s waiting, position %d of the line\n", name, position) },
		func(r commitqueue.Reclaimed) { logReclaim(out, r) },
	)
	if err != nil {
		say(os.Stderr, "[commit-queue] %s: %v\n", name, err)
		return 1
	}
	say(out, "[commit-slot] %s holds slot-%d from %s (owner pid %d)\n", name, slot.Number, time.Unix(0, slot.StartedAt).Format("15:04:05"), ownerPID)
	return 0
}

// releaseSlot frees whatever name holds or is waiting for in this repo.
func releaseSlot(name string, out io.Writer) int {
	q, _, repo, err := openQueue(".", 0)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	freed, err := q.Release(name, repo.CommonDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	for _, n := range freed {
		say(out, "[commit-slot] %s released slot-%d\n", name, n)
	}
	return 0
}

// printStatus lists holders and waiters in the order they will be served.
func printStatus(asJSON bool, out io.Writer) int {
	q, _, _, err := openQueue(".", 0)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	snap, err := q.Snapshot()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if asJSON {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		if err := enc.Encode(struct {
			Dir string `json:"dir"`
			commitqueue.Snapshot
		}{q.Dir(), snap}); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		return 0
	}
	writeStatusText(out, q.Dir(), snap, time.Now(), whereReader(q))
	return 0
}

// whereLookup finds where a run's checks ran, by run name and repository
// (its common dir, as the queue records it); nil when unknown.
type whereLookup func(name, repo string) *queuedash.Where

// whereReader reads runs' where files from q's runs directory.
func whereReader(q *commitqueue.Queue) whereLookup {
	return func(name, repo string) *queuedash.Where {
		dir := runsDir(q, repoInfo{Key: commitqueue.RepoKey(repo)})
		return queuedash.ReadWhere(queuedash.WhereFile(dir, name))
	}
}

func writeStatusText(out io.Writer, dir string, snap commitqueue.Snapshot, now time.Time, whereOf whereLookup) {
	say(out, "%d of %d slots held · %d waiting · %s\n", len(snap.Held), snap.Slots, len(snap.Waiting), dir)
	for _, s := range snap.Held {
		say(out, "  slot-%d  %-28s %-24s %s%s\n", s.Number, s.Name, commitqueue.RepoLabel(s.Repo), roundDur(now.Sub(time.Unix(0, s.StartedAt))), whereTag(whereOf(s.Name, s.Repo)))
	}
	for i, t := range snap.Waiting {
		say(out, "  #%-5d %-28s %-24s waiting %s%s\n", i+1, t.Name, commitqueue.RepoLabel(t.Repo), roundDur(now.Sub(time.Unix(0, t.Arrived()))), whereTag(whereOf(t.Name, t.Repo)))
	}
}

// whereTag is " [Tower]" for a run whose checks ran on Tower, and empty
// when where they ran is unknown.
func whereTag(w *queuedash.Where) string {
	if w == nil || w.Label == "" {
		return ""
	}
	return " [" + w.Label + "]"
}

func roundDur(d time.Duration) time.Duration {
	if d < 0 {
		return 0
	}
	return d.Round(time.Second)
}

// moveWaiter puts this repo's waiter name at position (1 is next) and prints
// the line as it now stands.
func moveWaiter(name, position string, out, errOut io.Writer) int {
	at, err := strconv.Atoi(position)
	if err != nil || at < 1 {
		say(errOut, "position must be a whole number from 1, got %q\n", position)
		return 2
	}
	q, _, repo, err := openQueue(".", 0)
	if err != nil {
		say(errOut, "%v\n", err)
		return 1
	}
	if err := q.Move(name, repo.CommonDir, at); err != nil {
		say(errOut, "%v\n", err)
		return 1
	}
	say(out, "[commit-queue] moved %s to #%d\n", name, at)
	return printStatus(false, out)
}

// stopRun stops this repo's run name: a running commit is aborted and frees
// its slot, a waiting one leaves the line.
func stopRun(name string, out, errOut io.Writer) int {
	q, _, repo, err := openQueue(".", 0)
	if err != nil {
		say(errOut, "%v\n", err)
		return 1
	}
	stopped, err := q.Stop(name, repo.CommonDir)
	if err != nil {
		say(errOut, "%v\n", err)
		return 1
	}
	if stopped.Held {
		say(out, "[commit-queue] stopping %s: its commit is being aborted and slot-%d freed\n", name, stopped.Slot)
		return 0
	}
	say(out, "[commit-queue] stopping %s: it is leaving the line\n", name)
	return 0
}

// requeueRun sends this repo's running run name back to the line at
// position: its commit is aborted and rerun when it is served again.
func requeueRun(name, position string, out, errOut io.Writer) int {
	at, err := strconv.Atoi(position)
	if err != nil || at < 1 {
		say(errOut, "position must be a whole number from 1, got %q\n", position)
		return 2
	}
	q, _, repo, err := openQueue(".", 0)
	if err != nil {
		say(errOut, "%v\n", err)
		return 1
	}
	stopped, err := q.Requeue(commitqueue.RunRef{Name: name, Repo: repo.CommonDir}, at)
	if err != nil {
		say(errOut, "%v\n", err)
		return 1
	}
	say(out, "[commit-queue] requeuing %s: its commit is being aborted, slot-%d freed, and it goes back in at #%d\n", name, stopped.Slot, at)
	return 0
}

// swapRuns gives this repo's running run's slot to its waiting run.
func swapRuns(running, waiting string, out, errOut io.Writer) int {
	q, _, repo, err := openQueue(".", 0)
	if err != nil {
		say(errOut, "%v\n", err)
		return 1
	}
	err = q.Swap(commitqueue.RunRef{Name: running, Repo: repo.CommonDir}, commitqueue.RunRef{Name: waiting, Repo: repo.CommonDir})
	if err != nil {
		say(errOut, "%v\n", err)
		return 1
	}
	say(out, "[commit-queue] swapping: %s takes the slot %s frees; %s goes back in at #2\n", waiting, running, running)
	return 0
}

// skipSteps asks this repo's queued run name to skip steps. It refuses an
// agent's shell: skipping a check is the person's call, as `--skip` and
// `--no-verify` are, and an agent must ask them instead.
func skipSteps(name string, stepNames []string, out, errOut io.Writer) int {
	if isAgentShell() {
		say(errOut, "commit-queue skip refused: an agent may not skip a run's checks. Ask the person to skip %s from their own terminal or the dashboard.\n", strings.Join(stepNames, ", "))
		return 1
	}
	q, _, repo, err := openQueue(".", 0)
	if err != nil {
		say(errOut, "%v\n", err)
		return 1
	}
	if err := q.Skip(commitqueue.RunRef{Name: name, Repo: repo.CommonDir}, stepNames...); err != nil {
		say(errOut, "%v\n", err)
		return 1
	}
	say(out, "[commit-queue] %s will skip: %s\n", name, strings.Join(stepNames, ", "))
	return 0
}
