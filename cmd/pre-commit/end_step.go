package main

import (
	"errors"
	"fmt"
	"io"
	"os/exec"
	"slices"
	"time"
)

// errStepAbandoned is returned for a command that would have started for a
// check a skip has already ended.
var errStepAbandoned = errors.New("the check was skipped")

// writesFiles are the checks that finish once they run, whatever is skipped:
// they change files of the repository, and one ended halfway would leave them
// half written. The steps before the checks (Formatting, Tiers gen, Lingui
// extract) do too, and nothing ends those either.
var writesFiles = map[string]bool{"convexValidation": true}

// hasOwnSteps are the checks made of steps that each see to their own skip.
var hasOwnSteps = map[string]bool{
	"lint": true, "typecheck": true, "tests": true, "e2e": true, "oracles": true,
}

// runCheck runs fn as the check with this features key and step name. A skip
// ends it at once, unless it writes files or is made of steps of its own.
func runCheck(w io.Writer, name, key string, fn func() error) error {
	if writesFiles[key] || hasOwnSteps[key] {
		return runStep(w, name, fn)
	}
	return runEndableStep(w, name, fn)
}

// runEndableStep is runStep for a check that only reads. A skip that arrives
// while it runs ends its commands and leaves fn behind: what fn still finds
// or prints counts for nothing.
func runEndableStep(w io.Writer, name string, fn func() error) error {
	if !beginStep(w, name) {
		return nil
	}
	done := make(chan error, 1)
	go func() { done <- fn() }()
	ticker := time.NewTicker(max(steps.refresh, 100*time.Millisecond))
	defer ticker.Stop()
	for {
		select {
		case err := <-done:
			finishStep(w, name, err)
			return err
		case <-ticker.C:
			if !steps.skipRequested(name) {
				continue
			}
			start, open := consumeStart(name)
			if !open {
				// It has printed its result, and is about to return.
				return <-done
			}
			steps.abandon(name)
			if compactMode() {
				_, _ = fmt.Fprintf(w, "  ✅ %s (%s, skipped)\n", name, stepTiming(start))
			}
			printSkippedOnRequest(w, name)
			return nil
		}
	}
}

// abandon ends step's commands, lets no other start for it, and silences the
// status lines it may still print.
func (c *stepControl) abandon(step string) {
	c.mu.Lock()
	c.abandoned[step] = true
	c.skipped[step] = true
	cmds := slices.Clone(c.running[step])
	c.mu.Unlock()
	c.endCommands(cmds, c.graceFor(step))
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
		return errStepSkipped
	}
	startInOwnProcessGroup(cmd)
	untrack, err := c.start(step, cmd)
	if errors.Is(err, errStepAbandoned) {
		return errStepSkipped
	}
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
