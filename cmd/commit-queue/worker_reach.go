package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"time"

	"github.com/milehighideas/claude-hooks/internal/commitqueue"
	"github.com/milehighideas/claude-hooks/internal/workerpool"
)

// reachLimits is how patiently a run connects to the worker it was sent to. A
// phone hotspot or a busy machine makes a connection that works take 10
// seconds, so giving up early fails a commit for nothing.
type reachLimits struct {
	// attempt is how long one connection may take.
	attempt time.Duration
	// pause is the time between attempts, and total when the last may start.
	pause, total time.Duration
}

var reach = reachLimits{attempt: 15 * time.Second, pause: 3 * time.Second, total: 40 * time.Second}

// reachWorker probes w until it answers or reach is used up, and returns its
// last status.
func reachWorker(ctx context.Context, w workerpool.Worker) workerpool.Status {
	deadline := time.Now().Add(reach.total)
	for {
		st := workerpool.Probe(ctx, []workerpool.Worker{w}, reach.attempt, probeShell)[0]
		if st.Reachable || !time.Now().Add(reach.pause).Before(deadline) {
			return st
		}
		select {
		case <-ctx.Done():
			return st
		case <-time.After(reach.pause):
		}
	}
}

// checkWorker makes sure the worker a run was sent to answers before its commit
// starts, and records what it found, so that a worker that does not gets no
// more runs until it answers the dashboard. A record from before this machine
// slept says nothing, which is how a run can be sent to such a worker.
func checkWorker(ctx context.Context, q *commitqueue.Queue, name string) error {
	pool, err := workerpool.LoadPool(workerpool.DefaultPath())
	if err != nil {
		return nil // The hook says what is wrong with the file.
	}
	w, ok := pool.Find(name)
	if !ok || !w.IsEnabled() {
		return nil
	}
	st := reachWorker(ctx, w)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	path := filepath.Join(q.Dir(), workerpool.ReachabilityFile)
	if err := workerpool.RecordProbe(path, st, time.Now()); err != nil {
		return fmt.Errorf("record that %s was probed: %w", w.Label, err)
	}
	if !st.Reachable {
		return errors.New(st.Error)
	}
	return nil
}

// sayPinnedToDownWorker tells, in a waiting run's log, that it waits for a
// worker that does not answer.
func sayPinnedToDownWorker(q *commitqueue.Queue, ref commitqueue.RunRef, log io.Writer) {
	ctl, err := q.ReadControl(ref)
	if err != nil || ctl.Target == "" || ctl.Target == commitqueue.TargetLocal {
		return
	}
	if !workerpool.Unreachable(filepath.Join(q.Dir(), workerpool.ReachabilityFile), time.Now())[ctl.Target] {
		return
	}
	pool, err := workerpool.LoadPool(workerpool.DefaultPath())
	if err != nil {
		return
	}
	say(log, "[commit-queue] %s is pinned to %s, which does not answer; it starts once %s does, or on another target\n",
		ref.Name, targetLabel(pool, ctl.Target), targetLabel(pool, ctl.Target))
}
