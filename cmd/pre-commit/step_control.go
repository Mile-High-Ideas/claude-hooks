package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/milehighideas/claude-hooks/internal/commitqueue"
	"github.com/milehighideas/claude-hooks/internal/proctree"
)

// ControlEnv names the variable commit-queue sets to this run's control
// file, which lists the steps someone asked to skip.
const ControlEnv = "COMMIT_QUEUE_CONTROL"

// stepControl knows which steps this run was asked to skip, and which
// process groups each running step has started, so a skip that arrives
// mid-step can end it and a stop can end them all.
type stepControl struct {
	path string
	// fixed is the skip list the run had when its commit started
	// (commitqueue.SkipEnv), the one a run on another machine gets, since
	// it cannot read the control file.
	fixed []string
	// refresh is how stale the cached skip list may be.
	refresh time.Duration
	// grace is how long a skipped step's processes get after SIGTERM.
	grace time.Duration
	// e2eGrace is the same for an e2e suite (e2eSkipGrace).
	e2eGrace time.Duration

	mu     sync.Mutex
	readAt time.Time
	skip   []string
	// skipAll is the control file's request to skip every remaining check.
	skipAll bool
	// skippedByAll is true once skipAll kept a step from running or ended one.
	skippedByAll bool
	running      map[string][]*exec.Cmd
	skipped      map[string]bool
	// endable holds the running checks that a skip ends at once, and
	// abandoned those it did end (runEndableStep).
	endable   map[string]bool
	abandoned map[string]bool
	// stopping is true once this run is being stopped: nothing starts then.
	stopping bool
	// ending counts the skipped steps whose processes are still being ended.
	ending sync.WaitGroup

	// end is the early end of the e2e suites (endSuites).
	end suiteEnd

	// pause is the state of a pause asked through the control file.
	pause pauseState
}

func newStepControl(path string, fixed []string) *stepControl {
	return &stepControl{
		path:      path,
		fixed:     fixed,
		refresh:   time.Second,
		grace:     3 * time.Second,
		e2eGrace:  e2eSkipGrace,
		running:   map[string][]*exec.Cmd{},
		skipped:   map[string]bool{},
		endable:   map[string]bool{},
		abandoned: map[string]bool{},
		end:       newSuiteEnd(),
		pause:     newPauseState(),
	}
}

// steps is this process's step control, from the commit queue's handoff.
var steps = newStepControl(os.Getenv(ControlEnv), commitqueue.SplitSkip(os.Getenv(commitqueue.SkipEnv)))

// skipRequested reports whether step, or a group it belongs to ("Tests"
// for "Tests web"), is on the skip list, or every check is to be skipped.
func (c *stepControl) skipRequested(step string) bool {
	if c.skipAllRequested() {
		c.mu.Lock()
		c.skippedByAll = true
		c.mu.Unlock()
		return true
	}
	return c.onSkipList(step)
}

// onSkipList reports whether step, or a group it belongs to, was asked to be
// skipped by name.
func (c *stepControl) onSkipList(step string) bool {
	for _, name := range c.skipList() {
		if step == name || shownAs(step) == name || strings.HasPrefix(step, name+" ") {
			return true
		}
	}
	return false
}

// skipList returns the skip list: the one the run started with, and the
// control file's, reread at most once per refresh.
func (c *stepControl) skipList() []string {
	if c.path == "" {
		return c.fixed
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.refreshLocked()
	return append(slices.Clone(c.fixed), c.skip...)
}

// beginStep announces step on w, or when it was asked to be skipped,
// prints it as skipped and returns false so the caller does no work.
func beginStep(w io.Writer, step string) bool {
	steps.waitWhilePaused()
	printStartTo(w, step)
	if !steps.skipRequested(step) {
		return true
	}
	printStatusTo(w, step, true, "skipped")
	printSkippedOnRequest(w, step)
	return false
}

// printSkippedOnRequest says a step was skipped because someone asked, also
// in compact mode: the commit-queue dashboard reads this line to tell an
// asked-for skip from a suite skipped for an earlier pass.
func printSkippedOnRequest(w io.Writer, step string) {
	stepLine(w, "   ⏩ %s skipped on request (commit-queue skip)\n", shownAs(step))
}

// errStepSkipped is returned for a step whose processes were ended because
// someone asked to skip it while it ran.
var errStepSkipped = errors.New("skipped on request")

// runCaptured runs cmd for step in its own process group, tracked so a skip
// or a stop can end the whole group, and returns its combined output. A
// skip mid-run returns errStepSkipped.
func (c *stepControl) runCaptured(step string, cmd *exec.Cmd) (string, error) {
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	startInOwnProcessGroup(cmd)
	untrack, err := c.start(step, cmd)
	if err != nil {
		return "", err
	}
	err = cmd.Wait()
	untrack()
	proctree.EndGroup(cmd.Process.Pid, c.grace)
	if c.wasSkipped(step) {
		return stripANSI(output.String()), errStepSkipped
	}
	return stripANSI(output.String()), err
}

// errRunStopping is returned for a command that would have started after the
// run was told to stop. Without it a suite ended by the stop, which looks like
// a failure, was started again by its retry and outlived the run.
var errRunStopping = errors.New("the run is being stopped")

// start starts cmd and tracks it for step, unless the run is being stopped or a
// skip has ended the step (errStepSkipped), or the suites were ended early and
// it is one (errSuiteEnded).
// Both happen under the lock beginStopping takes, so a command either runs by
// the time the run's processes are listed, or never starts.
func (c *stepControl) start(step string, cmd *exec.Cmd) (func(), error) {
	c.mu.Lock()
	if c.stopping {
		c.mu.Unlock()
		return nil, errRunStopping
	}
	if c.skipped[step] {
		c.mu.Unlock()
		return nil, errStepSkipped
	}
	if c.end.reason != "" && isSuiteStep(step) {
		c.mu.Unlock()
		return nil, errSuiteEnded
	}
	err := cmd.Start()
	c.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return c.track(step, cmd), nil
}

// beginStopping makes every later start fail.
func (c *stepControl) beginStopping() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.stopping = true
}

// track records cmd as running for step until the returned func is called.
func (c *stepControl) track(step string, cmd *exec.Cmd) func() {
	c.mu.Lock()
	c.running[step] = append(c.running[step], cmd)
	c.mu.Unlock()
	return func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		cmds := c.running[step]
		for i, other := range cmds {
			if other == cmd {
				c.running[step] = append(cmds[:i], cmds[i+1:]...)
				break
			}
		}
		if len(c.running[step]) == 0 {
			delete(c.running, step)
		}
	}
}

// wasSkipped reports whether step was ended by a skip.
func (c *stepControl) wasSkipped(step string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.skipped[step]
}

// endSkippedSteps ends every running step now on the skip list: SIGTERM to
// all its processes, then SIGKILL after its grace. The running steps are
// copied first: skipRequested may reread the control file, and the map
// must not be ranged over while track changes it.
func (c *stepControl) endSkippedSteps() {
	c.mu.Lock()
	candidates := make([]string, 0, len(c.running))
	for step := range c.running {
		if !c.skipped[step] {
			candidates = append(candidates, step)
		}
	}
	c.mu.Unlock()
	for _, step := range candidates {
		if !c.skipRequested(step) {
			continue
		}
		c.endStep(step)
	}
}

// stopGrace is how long the checks get between SIGTERM and SIGKILL when the
// run is stopped: less than commit-queue gives this process.
const stopGrace = 15 * time.Second

// e2eSkipGrace is how long a skipped e2e suite gets after SIGTERM: its
// teardown stops the servers it started (a web server, a local backend, an
// emulator connection) and frees their ports, which takes longer than a
// test runner needs.
const e2eSkipGrace = 20 * time.Second

// graceFor is how long step's processes get between SIGTERM and SIGKILL.
func (c *stepControl) graceFor(step string) time.Duration {
	if isSuiteStep(step) {
		return c.e2eGrace
	}
	return c.grace
}

// endCommands ends cmds, in the background, with everything they started,
// whatever process group it is in now.
func (c *stepControl) endCommands(cmds []*exec.Cmd, grace time.Duration) {
	var pids []int
	for _, cmd := range cmds {
		pids = append(pids, cmd.Process.Pid)
	}
	if len(pids) == 0 {
		return
	}
	c.ending.Add(1)
	go func() {
		defer c.ending.Done()
		proctree.End(pids, grace)
	}()
}

// watch ends skipped steps as skips arrive, every refresh (at least every
// 100ms), until done closes. It does nothing when no control file was
// handed over.
func (c *stepControl) watch(done <-chan struct{}) {
	if c.path == "" {
		return
	}
	ticker := time.NewTicker(max(c.refresh, 100*time.Millisecond))
	defer ticker.Stop()
	for {
		select {
		case <-done:
			c.resumeAll()
			return
		case <-ticker.C:
			c.applyPause()
			c.endSkippedSteps()
			c.endSuitesIfAsked()
		}
	}
}

// endOwnChildren ends every process under this one within about grace. Checks
// that do not go through start (a linter, say) may still start one while the
// others end, so it looks again, a few times at most.
func endOwnChildren(grace time.Duration) {
	deadline := time.Now().Add(grace)
	for range 5 {
		children := proctree.Children(os.Getpid())
		if len(children) == 0 {
			return
		}
		proctree.End(children, max(0, time.Until(deadline)))
	}
}

// stopChecksOnSignal makes SIGINT, SIGTERM and SIGHUP end every process under
// this one before it exits with the conventional code: checks have process
// groups of their own, which do not get the signal that stopped it. Each gets
// its time to clean up, and nothing new starts. A pause in effect is lifted
// first, so frozen checks can act on the signals they are sent.
func stopChecksOnSignal() {
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		sig := <-sigs
		steps.beginStopping()
		steps.resumeAll()
		endOwnChildren(stopGrace)
		code := 130
		switch sig {
		case syscall.SIGTERM:
			code = 143
		case syscall.SIGHUP:
			code = 129
		}
		os.Exit(code)
	}()
}
