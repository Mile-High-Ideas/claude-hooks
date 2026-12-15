package main

import (
	"bytes"
	"errors"
	"fmt"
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

	mu      sync.Mutex
	readAt  time.Time
	skip    []string
	running map[string][]*exec.Cmd
	skipped map[string]bool

	// pause is the state of a pause asked through the control file.
	pause pauseState
}

func newStepControl(path string, fixed []string) *stepControl {
	return &stepControl{
		path:     path,
		fixed:    fixed,
		refresh:  time.Second,
		grace:    3 * time.Second,
		e2eGrace: e2eSkipGrace,
		running:  map[string][]*exec.Cmd{},
		skipped:  map[string]bool{},
		pause:    newPauseState(),
	}
}

// steps is this process's step control, from the commit queue's handoff.
var steps = newStepControl(os.Getenv(ControlEnv), commitqueue.SplitSkip(os.Getenv(commitqueue.SkipEnv)))

// skipRequested reports whether step, or a group it belongs to ("Tests"
// for "Tests web"), is on the skip list.
func (c *stepControl) skipRequested(step string) bool {
	for _, name := range c.skipList() {
		if step == name || strings.HasPrefix(step, name+" ") {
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
	_, _ = fmt.Fprintf(w, "   ⏩ %s skipped on request (commit-queue skip)\n", step)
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
	if err := cmd.Start(); err != nil {
		return "", err
	}
	untrack := c.track(step, cmd)
	err := cmd.Wait()
	untrack()
	if c.wasSkipped(step) {
		return stripANSI(output.String()), errStepSkipped
	}
	return stripANSI(output.String()), err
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
// its process groups, then SIGKILL after its grace. The running steps are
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
		c.mu.Lock()
		cmds := slices.Clone(c.running[step])
		c.skipped[step] = true
		c.mu.Unlock()
		c.endGroups(cmds, c.graceFor(step))
	}
}

// e2eSkipGrace is how long a skipped e2e suite gets after SIGTERM: its
// teardown stops the servers it started (a web server, a local backend, an
// emulator connection) and frees their ports, which takes longer than a
// test runner needs.
const e2eSkipGrace = 20 * time.Second

// graceFor is how long step's processes get between SIGTERM and SIGKILL.
func (c *stepControl) graceFor(step string) time.Duration {
	if strings.HasPrefix(step, commitqueue.EndToEndStep+" ") {
		return c.e2eGrace
	}
	return c.grace
}

// endGroups sends each group SIGTERM, and SIGKILL after grace.
func (c *stepControl) endGroups(cmds []*exec.Cmd, grace time.Duration) {
	if len(cmds) == 0 {
		return
	}
	for _, cmd := range cmds {
		_ = terminateProcessGroup(cmd)
		_ = continueProcessGroup(cmd)
	}
	go func() {
		time.Sleep(grace)
		for _, cmd := range cmds {
			_ = killProcessGroup(cmd)
		}
	}()
}

// killAll kills every tracked process group, for a pre-commit run that is
// itself being stopped: groups of their own do not get the signal that
// stopped it.
func (c *stepControl) killAll() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, cmds := range c.running {
		for _, cmd := range cmds {
			_ = killProcessGroup(cmd)
		}
	}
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
		}
	}
}

// stopTrackedGroupsOnSignal makes SIGINT, SIGTERM and SIGHUP (a remote
// run whose ssh link dropped) end every tracked process group before this
// process exits with the conventional code. A pause in effect is lifted
// first, so frozen checks can act on the signals they are sent.
func stopTrackedGroupsOnSignal() {
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		sig := <-sigs
		steps.resumeAll()
		steps.killAll()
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
