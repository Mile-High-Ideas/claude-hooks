package main

import (
	"os"
	"sync"
	"time"
)

// E2EWaitingEnv names the file a suite keeps while it waits for something other
// runs use too, such as a shared emulator. That time counts towards none of its
// limits.
const E2EWaitingEnv = "E2E_WAITING"

// waitClock adds up how long the file at path has existed.
type waitClock struct {
	path string
	// most is the most it adds up to, so that a file left behind cannot keep a
	// suite going for ever.
	most time.Duration

	mu     sync.Mutex
	waited time.Duration
}

// waitTick is how often a waitClock looks.
const waitTick = 100 * time.Millisecond

// watch looks for the file until finished closes. An empty path is never there.
func (c *waitClock) watch(finished <-chan struct{}) {
	if c.path == "" {
		return
	}
	go func() {
		ticker := time.NewTicker(waitTick)
		defer ticker.Stop()
		last, paused := time.Now(), steps.pausedTime()
		for {
			select {
			case <-finished:
				return
			case <-ticker.C:
				now, pausedNow := time.Now(), steps.pausedTime()
				// Paused time is left out of the limits already.
				c.look(now.Sub(last) - (pausedNow - paused))
				last, paused = now, pausedNow
			}
		}
	}()
}

// look counts the time since the last look when the file is there.
func (c *waitClock) look(since time.Duration) {
	if _, err := os.Stat(c.path); err != nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.waited = min(c.waited+since, c.most)
}

// time is how long the suite has waited so far.
func (c *waitClock) time() time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.waited
}
