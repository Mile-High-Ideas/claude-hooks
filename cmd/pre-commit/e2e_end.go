package main

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/milehighideas/claude-hooks/internal/commitqueue"
)

// errSuiteEnded is returned for a suite that another check's failure ended, or
// kept from starting (e2eConfig.endOnFailure).
var errSuiteEnded = errors.New("ended early")

// suiteEnd is the early end of a run's e2e suites. It is guarded by
// stepControl.mu.
type suiteEnd struct {
	// asked is the reason in the control file: a check failed on the worker
	// that has this run's other checks.
	asked string
	// reason is why the suites end, such as "Typecheck failed", or "".
	reason string
	// here is true when the check that failed ran in this process, which then
	// fails for that check.
	here bool
	// done is closed once reason is set.
	done chan struct{}
	// steps are the suites that were running then.
	steps map[string]bool
	// cut is true once a suite was reported as ended.
	cut bool
}

func newSuiteEnd() suiteEnd {
	return suiteEnd{done: make(chan struct{}), steps: map[string]bool{}}
}

// endSuitesFor ends the e2e suites because the check name failed: the commit is
// blocked whatever they find. The line it prints reaches the suites this run
// has on another machine (commitqueue.EndingSuitesPrefix). A run whose checks
// are being skipped commits all the same, so nothing ends for it.
func endSuitesFor(w io.Writer, name string) {
	if steps.skipAllRequested() {
		return
	}
	reason := name + " failed"
	if steps.endSuites(reason, true) {
		_, _ = fmt.Fprintf(w, "%s%s\n", commitqueue.EndingSuitesPrefix, reason)
	}
}

// endSuites ends every running e2e suite and lets no other start. Only the
// first call does anything, and returns true. here says that the check failed in
// this process.
func (c *stepControl) endSuites(reason string, here bool) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.end.reason != "" {
		return false
	}
	c.end.reason, c.end.here = reason, here
	close(c.end.done)
	for step, cmds := range c.running {
		if !isSuiteStep(step) || c.skipped[step] {
			continue
		}
		c.end.steps[step] = true
		c.endCommands(slices.Clone(cmds), c.graceFor(step))
	}
	return true
}

// endSuitesIfAsked ends the suites when the control file says so.
func (c *stepControl) endSuitesIfAsked() {
	c.mu.Lock()
	c.refreshLocked()
	reason := c.end.asked
	c.mu.Unlock()
	if reason != "" {
		c.endSuites(reason, false)
	}
}

// suitesEnded is closed once the suites are ended early.
func (c *stepControl) suitesEnded() <-chan struct{} { return c.end.done }

// endReason is why the suites were ended early, or "".
func (c *stepControl) endReason() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.end.reason
}

// endedSuites is why suites were ended early, or "" when none was: a check may
// fail once every suite is through.
func (c *stepControl) endedSuites() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.end.cut {
		return ""
	}
	return c.end.reason
}

// endedElsewhere is an error when suites were ended for a check that failed in
// another process: nothing else fails this one, and it must not read as if its
// suites had passed.
func (c *stepControl) endedElsewhere() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.end.cut || c.end.here {
		return nil
	}
	return fmt.Errorf("end-to-end tests ended early: %s", c.end.reason)
}

// suiteWasEnded reports whether step was running when the suites were ended.
func (c *stepControl) suiteWasEnded(step string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.end.steps[step]
}

func isSuiteStep(step string) bool {
	return strings.HasPrefix(step, commitqueue.EndToEndStep+" ")
}

// printEnded prints the status of a step that another check's failure ended. It
// is neither passed nor failed, and the dashboard shows it as ended.
func printEnded(w io.Writer, step, reason string) {
	if !stepOpen(step) {
		printStartTo(w, step)
	}
	start, _ := consumeStart(step)
	if compactMode() {
		stepLine(w, "  ⏹ %s (%s, ended: %s)\n", shownAs(step), stepTiming(start), reason)
		return
	}
	_, _ = fmt.Fprintf(w, "   ⏹ %s ended early: %s\n", shownAs(step), reason)
}

// reportEndedSuite prints an ended suite and keeps what it had put out. No pass
// is recorded for it, and it has no findings: it did not fail.
func reportEndedSuite(w io.Writer, suite E2ESuite, output string) {
	steps.mu.Lock()
	steps.end.cut = true
	reason := steps.end.reason
	steps.mu.Unlock()
	printEnded(w, e2eStepName(suite), reason)
	if reportDir == "" {
		return
	}
	full := fmt.Sprintf("END-TO-END: %s\nResult: ENDED EARLY, because %s\n\n%s", strings.ToUpper(suite.shown()), reason, output)
	_ = writeDualReport(reportDir, "e2e", e2eReportName(suite), "", full)
}
