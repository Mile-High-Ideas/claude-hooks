package main

import (
	"fmt"
	"io"
	"os/exec"
	"slices"
	"time"
)

// writesFiles are the checks that finish once they run, whatever is skipped:
// they change files of the repository, and one ended halfway would leave them
// half written. The steps before the checks (Formatting, Tiers gen, Lingui
// extract) do too, and nothing ends those either.
var writesFiles = map[string]bool{"convexValidation": true}

// hasOwnSteps are the checks made of steps that each see to their own skip.
var hasOwnSteps = map[string]bool{
	"lint": true, "typecheck": true, "tests": true, "e2e": true, "oracles": true,
}

// reportFolders maps the report folder of each check a skip ends at once to its
// step name, so that nothing is reported for it any more once it was skipped.
var reportFolders = map[string]string{
	"build-check":         "Build check",
	"bundle-check":        "Bundle check",
	"console-check":       "Console check",
	"convex-check":        "Convex check",
	"data-layer-check":    "Data layer check",
	"frontend-structure":  "Frontend structure",
	"go-lint":             "Go linting",
	"go-missing-tests":    "Go missing tests",
	"go-tests":            "Go tests",
	"missing-tests":       "Missing tests",
	"mock-check":          "Mock check",
	"native-build":        "Native build",
	"next-image":          "Next image refs",
	"next-link":           "Next link check",
	"redundant-createdat": "Redundant createdAt",
	"srp":                 "SRP compliance",
	"srpNative":           "SRP native compliance",
	"stub-tests":          "Stub tests",
	"test-coverage":       "Test coverage",
	"test-files":          "Test files",
	"test-quality":        "Test quality",
	"test-substance":      "Test substance",
	"vitest-assertions":   "Vitest assertions",
}

// runCheck runs fn as the check with this features key and step name. A skip
// ends it at once, unless it writes files or is made of steps of its own. A
// check that was asked to be skipped never fails the commit: one that failed
// before the skip reached it keeps its failed line.
func runCheck(w io.Writer, name, key string, fn func() error) error {
	run := runEndableStep
	if writesFiles[key] || hasOwnSteps[key] {
		run = runStep
	}
	err := run(w, name, fn)
	if err != nil && steps.onSkipList(name) {
		_, _ = fmt.Fprintf(w, "   %s failed before its skip reached it, and does not block the commit\n", name)
		return nil
	}
	return err
}

// runEndableStep is runStep for a check that only reads. A skip that arrives
// while it runs ends its commands and leaves fn behind: what fn still finds,
// prints or reports counts for nothing.
func runEndableStep(w io.Writer, name string, fn func() error) error {
	if !beginStep(w, name) {
		return nil
	}
	steps.setEndable(name)
	done := make(chan error, 1)
	go func() { done <- fn() }()
	ticker := time.NewTicker(max(steps.refresh, 100*time.Millisecond))
	defer ticker.Stop()
	for {
		select {
		case err := <-done:
			if steps.isAbandoned(name) {
				printAbandoned(w, name)
				return nil
			}
			finishStep(w, name, err)
			return err
		case <-ticker.C:
			if !steps.skipRequested(name) {
				continue
			}
			if !stepOpen(name) {
				// It has printed its result, and is about to return.
				return <-done
			}
			steps.endStep(name)
			printAbandoned(w, name)
			return nil
		}
	}
}

// printAbandoned prints the status of a check a skip ended while it ran.
func printAbandoned(w io.Writer, name string) {
	start, _ := consumeStart(name)
	if compactMode() {
		stepLine(w, "  ✅ %s (%s, skipped)\n", name, stepTiming(start))
	}
	printSkippedOnRequest(w, name)
}

// setEndable marks step as one a skip abandons (runEndableStep).
func (c *stepControl) setEndable(step string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.endable[step] = true
}

// endStep marks step as skipped and ends its commands. A step that is endable
// is abandoned from then on, before any command of it is told to end: no other
// starts for it, and it prints and reports nothing more, so a command that was
// ended is never taken for a failure. Only the first call for a step does
// anything.
func (c *stepControl) endStep(step string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.skipped[step] {
		return
	}
	c.skipped[step] = true
	c.abandoned[step] = c.endable[step]
	// Under the lock: whoever sees the step as skipped must find its commands
	// counted in ending, or the run could exit before they are ended.
	c.endCommands(slices.Clone(c.running[step]), c.graceFor(step))
}

func (c *stepControl) isAbandoned(step string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.abandoned[step]
}

// run is cmd.Run for a command of step that only reads: in a process group of
// its own and tracked, so a skip ends it with everything it started. It
// returns errStepSkipped when a skip did, or came before it could start.
func (c *stepControl) run(step string, cmd *exec.Cmd) error {
	if c.skipRequested(step) {
		c.endStep(step)
		return errStepSkipped
	}
	startInOwnProcessGroup(cmd)
	untrack, err := c.start(step, cmd)
	if err != nil {
		return err
	}
	err = cmd.Wait()
	untrack()
	if c.wasSkipped(step) {
		return errStepSkipped
	}
	return err
}
