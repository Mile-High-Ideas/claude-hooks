package main

import (
	"context"
	"io"
	"path/filepath"
	"time"

	"github.com/milehighideas/claude-hooks/internal/commitqueue"
	"github.com/milehighideas/claude-hooks/internal/workerpool"
)

// poolRemotes tells the queue in stateDir about the remote workers in this
// machine's workers file, minus those the dashboard's last probe found down.
// It reads the files on each call, so an edit to the workers file applies to
// the next grant. Without a workers file there are no remotes, and the queue
// serves its own slots first come, first served, as before.
func poolRemotes(stateDir string) func() []commitqueue.Remote {
	return func() []commitqueue.Remote {
		pool, err := workerpool.LoadPool(workerpool.DefaultPath())
		if err != nil {
			return nil
		}
		down := workerpool.Unreachable(filepath.Join(stateDir, workerpool.ReachabilityFile), time.Now())
		var out []commitqueue.Remote
		for _, w := range pool.Workers {
			if !w.IsEnabled() {
				continue
			}
			out = append(out, commitqueue.Remote{Name: w.Name, Label: w.Label, Slots: w.Slots, Available: !down[w.Name]})
		}
		return out
	}
}

// reachabilityEvery is how often the dashboard probes the workers for the
// queue's scheduling.
const reachabilityEvery = 20 * time.Second

// probeWorkersForever records the workers' reachability in stateDir every
// reachabilityEvery, until ctx ends. Without a workers file it does nothing.
func probeWorkersForever(ctx context.Context, stateDir string, errOut io.Writer) {
	path := filepath.Join(stateDir, workerpool.ReachabilityFile)
	for {
		if pool, err := workerpool.LoadPool(workerpool.DefaultPath()); err == nil && len(pool.Workers) > 0 {
			statuses := workerpool.Probe(ctx, pool.Workers, 5*time.Second, probeShell)
			if err := workerpool.WriteReachability(path, statuses, time.Now()); err != nil {
				say(errOut, "commit-queue dashboard: %v\n", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(reachabilityEvery):
		}
	}
}

// poolTargets is where the dashboard can send a waiting run, from this
// machine's workers file; nothing without one.
func poolTargets() []workerpool.Target {
	pool, err := workerpool.LoadPool(workerpool.DefaultPath())
	if err != nil || len(pool.Workers) == 0 {
		return nil
	}
	return pool.Targets()
}
