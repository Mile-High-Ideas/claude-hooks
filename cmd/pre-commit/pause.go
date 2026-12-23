package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	"github.com/milehighideas/claude-hooks/internal/commitqueue"
)

// pauseState is what a pause asked through the control file
// (commit-queue pause) has done to this process's checks.
type pauseState struct {
	// wanted is the control file's pause flag, as last read. It is guarded
	// by stepControl.mu, with the skip list it is read with.
	wanted bool

	mu sync.Mutex
	// active is true from the freeze until the resume.
	active bool
	since  time.Time
	// total is the paused time of every pause that has ended.
	total time.Duration
	// frozen holds the processes this pause stopped.
	frozen map[int]bool
	// during holds the steps that were running when they were frozen.
	during map[string]bool
	out    io.Writer
}

func newPauseState() pauseState {
	return pauseState{frozen: map[int]bool{}, during: map[string]bool{}, out: os.Stdout}
}

// refreshLocked rereads the control file once refresh has passed since the
// last read. The caller holds c.mu.
func (c *stepControl) refreshLocked() {
	if time.Since(c.readAt) < c.refresh {
		return
	}
	if ctl, err := commitqueue.ReadControlFile(c.path); err == nil {
		c.skip = ctl.Skip
		c.skipAll = ctl.SkipChecks
		c.end.asked = ctl.EndSuites
		c.pause.wanted = ctl.Paused()
	}
	c.readAt = time.Now()
}

// pauseRequested reports whether the run was asked to pause. Without a
// control file it never is.
func (c *stepControl) pauseRequested() bool {
	if c.path == "" {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.refreshLocked()
	return c.pause.wanted
}

// applyPause brings the checks in line with the control file: while a pause
// is asked it freezes every process under this one (again each round, for
// any that started since), and once it is lifted it lets them all go on.
func (c *stepControl) applyPause() {
	if !c.pauseRequested() {
		c.resumeAll()
		return
	}
	c.pause.mu.Lock()
	defer c.pause.mu.Unlock()
	first := !c.pause.active
	if first {
		c.pause.active = true
		c.pause.since = time.Now()
	}
	freezeDescendants(os.Getpid(), c.pause.frozen)
	for _, step := range c.runningSteps() {
		c.pause.during[step] = true
	}
	if first {
		_, _ = fmt.Fprintf(c.pause.out, "   ⏸ paused on request (commit-queue pause): %d process(es) frozen\n", len(c.pause.frozen))
	}
}

// resumeAll ends a pause in effect: every process it froze, and any other
// under this one, is continued. It does nothing when no pause is in effect.
func (c *stepControl) resumeAll() {
	c.pause.mu.Lock()
	defer c.pause.mu.Unlock()
	if !c.pause.active {
		return
	}
	thawProcesses(os.Getpid(), c.pause.frozen)
	paused := time.Since(c.pause.since)
	c.pause.total += paused
	c.pause.active = false
	_, _ = fmt.Fprintf(c.pause.out, "   ▶ resumed after %s paused (commit-queue resume)\n", paused.Round(time.Second))
}

// runningSteps lists the steps with processes running.
func (c *stepControl) runningSteps() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	names := make([]string, 0, len(c.running))
	for step := range c.running {
		names = append(names, step)
	}
	return names
}

// pausedTime is how long this process's checks have been paused in all, the
// pause in effect included. A timeout subtracts the change in it over its
// wait, so a paused check is never timed out for the time it was frozen.
func (c *stepControl) pausedTime() time.Duration {
	c.pause.mu.Lock()
	defer c.pause.mu.Unlock()
	total := c.pause.total
	if c.pause.active {
		total += time.Since(c.pause.since)
	}
	return total
}

// waitWhilePaused holds a step back from starting while the run is paused.
func (c *stepControl) waitWhilePaused() {
	for c.pauseRequested() {
		time.Sleep(max(c.refresh, 100*time.Millisecond))
	}
}

// takeFrozenDuring reports whether step was frozen by a pause while it ran,
// and forgets it. Test runners time out on the wall clock, which goes on
// while their processes are frozen, so a step that fails after a pause is
// run again once (runAgainIfPaused).
func (c *stepControl) takeFrozenDuring(step string) bool {
	c.pause.mu.Lock()
	defer c.pause.mu.Unlock()
	was := c.pause.during[step]
	delete(c.pause.during, step)
	return was
}

// runAgainIfPaused runs step with run, and once more when the first run
// failed after a pause froze it: a test's own timeout counts the paused
// time, so its failure says nothing about the commit. A skip is not a
// failure and is never run again.
func (c *stepControl) runAgainIfPaused(step string, run func() (string, error)) (string, error) {
	output, err := run()
	if !c.takeFrozenDuring(step) || err == nil || errors.Is(err, errStepSkipped) || errors.Is(err, errSuiteEnded) {
		return output, err
	}
	_, _ = fmt.Fprintf(c.pause.out, "   ↻ %s failed after a pause froze it; running it again\n", step)
	again, err := run()
	c.takeFrozenDuring(step)
	return fmt.Sprintf("%s\n--- %s was paused mid-run and failed; its second run follows ---\n%s", output, step, again), err
}

// freezeDescendants stops every process under root not already in frozen,
// parents before their children so none starts a new one in between, and
// records it. A few rounds catch processes started while it ran.
func freezeDescendants(root int, frozen map[int]bool) {
	for range 3 {
		stopped := 0
		for _, pid := range descendants(root) {
			if frozen[pid] {
				continue
			}
			if stopProcess(pid) == nil {
				frozen[pid] = true
				stopped++
			}
		}
		if stopped == 0 {
			return
		}
	}
}

// thawProcesses continues every process in frozen and any other under root,
// and empties frozen. A process frozen here that left the tree (reparented
// when its parent ended) is still continued.
func thawProcesses(root int, frozen map[int]bool) {
	for pid := range frozen {
		_ = continueProcess(pid)
	}
	for _, pid := range descendants(root) {
		_ = continueProcess(pid)
	}
	clear(frozen)
}

// descendants lists the processes under root, parents before children.
func descendants(root int) []int {
	children := map[int][]int{}
	for _, p := range listProcesses() {
		children[p.ppid] = append(children[p.ppid], p.pid)
	}
	var out []int
	queue := []int{root}
	for len(queue) > 0 {
		pid := queue[0]
		queue = queue[1:]
		for _, child := range children[pid] {
			out = append(out, child)
			queue = append(queue, child)
		}
	}
	return out
}

// processEntry is one row of the process table.
type processEntry struct {
	pid, ppid int
}

// pauseAwareTimeout closes its channel once timeout has passed outside any
// pause and any time that waited counts, or never when finished closes first.
func pauseAwareTimeout(finished <-chan struct{}, timeout time.Duration, waited *waitClock) <-chan struct{} {
	fired := make(chan struct{})
	start := time.Now()
	excused := func() time.Duration { return steps.pausedTime() + waited.time() }
	excusedAtStart := excused()
	go func() {
		timer := time.NewTimer(timeout)
		defer timer.Stop()
		for {
			select {
			case <-finished:
				return
			case <-timer.C:
				active := time.Since(start) - (excused() - excusedAtStart)
				if active >= timeout {
					close(fired)
					return
				}
				timer.Reset(timeout - active)
			}
		}
	}()
	return fired
}
