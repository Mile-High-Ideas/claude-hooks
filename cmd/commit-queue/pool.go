package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/milehighideas/claude-hooks/internal/commitqueue"
	"github.com/milehighideas/claude-hooks/internal/queuedash"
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

// slotWorker names the runner a held slot's checks run on, from the where
// file its hook wrote (<state>/runs/<repo>/<name>.where.json), or "" when
// they run here or the hook has not said yet. A where file older than the
// slot belongs to an earlier run of the same name and is ignored.
func slotWorker(stateDir string) func(commitqueue.Slot) string {
	return func(s commitqueue.Slot) string {
		path := queuedash.WhereFile(filepath.Join(stateDir, "runs", commitqueue.RepoKey(s.Repo)), s.Name)
		info, err := os.Stat(path)
		if err != nil || info.ModTime().UnixNano() < s.StartedAt {
			return ""
		}
		where := queuedash.ReadWhere(path)
		if where == nil || where.Location != queuedash.LocationRemote {
			return ""
		}
		return where.Runner
	}
}

// poolDevices tells the dashboard this machine's label and the enabled
// workers, with what the dashboard's last probe found on each.
func poolDevices(stateDir string) func() (string, []queuedash.WorkerDevice) {
	return func() (string, []queuedash.WorkerDevice) {
		pool, err := workerpool.LoadPool(workerpool.DefaultPath())
		if err != nil {
			return workerpool.DefaultLocalLabel, nil
		}
		recorded := workerpool.RecordedStatuses(filepath.Join(stateDir, workerpool.ReachabilityFile), time.Now())
		var out []queuedash.WorkerDevice
		for _, w := range pool.Workers {
			if !w.IsEnabled() {
				continue
			}
			device := queuedash.WorkerDevice{Name: w.Name, Label: w.Label, Slots: w.Slots}
			if r, ok := recorded[w.Name]; ok {
				device.Probed, device.Down, device.Held = true, !r.Reachable, r.Held
			}
			out = append(out, device)
		}
		return pool.LocalLabel, out
	}
}

// reachabilityEvery is how often the dashboard probes the workers for the
// queue's scheduling.
const reachabilityEvery = 20 * time.Second

// reachabilityTimeout is how long a worker gets to answer that probe. Nobody
// waits on it, and an ssh connection from a loaded Mac can take over 5s.
const reachabilityTimeout = 10 * time.Second

// probeWorkersForever records the workers' reachability in stateDir every
// reachabilityEvery, until ctx ends. Without a workers file it does nothing.
func probeWorkersForever(ctx context.Context, stateDir string, errOut io.Writer) {
	path := filepath.Join(stateDir, workerpool.ReachabilityFile)
	for {
		if pool, err := workerpool.LoadPool(workerpool.DefaultPath()); err == nil && len(pool.Workers) > 0 {
			statuses := workerpool.Probe(ctx, pool.Workers, reachabilityTimeout, probeShell)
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
