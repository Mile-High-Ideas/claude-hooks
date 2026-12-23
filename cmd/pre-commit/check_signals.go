package main

import (
	"fmt"
	"io"
	"strings"
	"sync"
)

// checkSignals tracks when the checks run() launches in parallel finish, so
// one check can start only after others (e2eConfig.startAfter). A check is
// waited for only if it was launched in this run: a feature that is off,
// skipped with --skip or not affected by the staged files never blocks.
type checkSignals struct {
	mu         sync.Mutex
	done       map[string]chan struct{}
	dispatched chan struct{}
	sealOnce   sync.Once
}

func newCheckSignals() *checkSignals {
	return &checkSignals{
		done:       map[string]chan struct{}{},
		dispatched: make(chan struct{}),
	}
}

// launch records that the check named key (its .pre-commit.json feature
// name) is running, and returns the function that marks it finished.
func (s *checkSignals) launch(key string) (finish func()) {
	ch := make(chan struct{})
	s.mu.Lock()
	s.done[key] = ch
	s.mu.Unlock()
	var once sync.Once
	return func() { once.Do(func() { close(ch) }) }
}

// seal marks that every check of this run has been launched. Waiters need
// it: a check launched later than the waiter must still be waited for.
// Safe to call more than once.
func (s *checkSignals) seal() {
	s.sealOnce.Do(func() { close(s.dispatched) })
}

// running returns the keys, in order, that were launched in this run. It
// blocks until seal.
func (s *checkSignals) running(keys []string) []string {
	<-s.dispatched
	s.mu.Lock()
	defer s.mu.Unlock()
	var launched []string
	for _, key := range keys {
		if _, ok := s.done[key]; ok {
			launched = append(launched, key)
		}
	}
	return launched
}

// waitFor blocks until every check in keys that was launched in this run has
// finished, pass or fail.
func (s *checkSignals) waitFor(keys []string) {
	for _, key := range s.running(keys) {
		<-s.finished(key)
	}
}

// finished is closed when key, which running returned, has finished.
func (s *checkSignals) finished(key string) <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.done[key]
}

// waitForE2EStart holds the e2e check until the checks in startAfter that
// are running have finished, saying which ones it waits for.
func waitForE2EStart(w io.Writer, signals *checkSignals, startAfter []string) {
	if len(startAfter) == 0 {
		return
	}
	waiting := signals.running(startAfter)
	if len(waiting) == 0 {
		return
	}
	_, _ = fmt.Fprintf(w, "  ⏸ End-to-end tests start after: %s\n", strings.Join(waiting, ", "))
	signals.waitFor(waiting)
}

// validateStartAfter rejects e2eConfig.startAfter names that are not
// features (so a typo never silently waits for nothing) and e2e itself.
func validateStartAfter(names []string) error {
	known := featureFieldsByName(&Features{})
	for _, name := range names {
		if name == "e2e" {
			return fmt.Errorf("e2eConfig.startAfter: e2e cannot wait for itself")
		}
		if _, ok := known[name]; !ok {
			return fmt.Errorf("e2eConfig.startAfter: %q is not a feature in .pre-commit.json", name)
		}
	}
	return nil
}
