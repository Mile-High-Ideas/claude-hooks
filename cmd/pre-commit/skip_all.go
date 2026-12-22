package main

import (
	"fmt"
	"io"
	"time"
)

// skipAllRequested reports whether someone asked to let this commit through
// without its remaining checks (commit-queue skip --all, or the dashboard).
// Steps not started never start. Test and end-to-end suites that are running
// are ended, as a skip of each would; any other running check, such as a
// formatter, finishes, so nothing it writes or stages is left half done.
func (c *stepControl) skipAllRequested() bool {
	if c.path == "" {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.refreshLocked()
	return c.skipAll
}

// settle decides how the run ends, given what its checks returned. When every
// check was to be skipped, one that failed before that no longer blocks the
// commit; it stays a failed step in the log. The line it prints marks the run
// "checks skipped" on the dashboard. A request that came after the last check
// passed skipped nothing, and says nothing.
func (c *stepControl) settle(w io.Writer, err error) error {
	c.mu.Lock()
	c.readAt = time.Time{}
	c.mu.Unlock()
	if !c.skipAllRequested() {
		return err
	}
	c.mu.Lock()
	skipped := c.skippedByAll
	c.mu.Unlock()
	if err == nil && !skipped {
		return nil
	}
	_, _ = fmt.Fprintf(w, "   ⏩ all remaining checks skipped on request (commit-queue skip --all)\n")
	if err != nil {
		_, _ = fmt.Fprintf(w, "   the commit goes on although: %v\n", err)
	}
	return nil
}
