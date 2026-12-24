package main

import (
	"io"
	"os"
	"slices"

	"github.com/milehighideas/claude-hooks/internal/commitqueue"
)

// askedReason is why a suite runs that someone asked for. The dashboard tells
// such a suite by it (queuedash.askedReason).
const askedReason = "a request"

// notAskedReason is why an on-demand suite does not run. It is printed once the
// run takes no more requests, so the dashboard then offers none.
const notAskedReason = "it runs only when someone asks for it"

// withAskedSuites returns config with the comma-separated suites that
// --with-e2e names asked for.
func withAskedSuites(config E2EConfig, names string) E2EConfig {
	config.With = append(slices.Clone(config.With), commitqueue.SplitSkip(names)...)
	return config
}

// asksFor reports whether someone asked for the suite called name: on the
// command line, before the commit started, or since through the control file.
func (c E2EConfig) asksFor(name string) bool {
	return slices.Contains(c.With, name) || steps.asksForSuite(name)
}

// asksForSuite is the commit queue's part of asksFor. The control file is read
// each time, so that a request counts up to the moment the run closes.
func (c *stepControl) asksForSuite(name string) bool {
	if c.path != "" {
		if ctl, err := commitqueue.ReadControlFile(c.path); err == nil && slices.Contains(ctl.WithE2E, name) {
			return true
		}
	}
	return slices.Contains(commitqueue.SplitSkip(os.Getenv(commitqueue.WithE2EEnv)), name)
}

// suitesOn leaves out the suites that do not run on goos.
func suitesOn(suites []E2ESuite, goos string) []E2ESuite {
	return slices.DeleteFunc(slices.Clone(suites), func(s E2ESuite) bool {
		return len(s.OS) > 0 && !slices.Contains(s.OS, goos)
	})
}

func suitesNotIn(suites, others []E2ESuite) []E2ESuite {
	return slices.DeleteFunc(slices.Clone(suites), func(s E2ESuite) bool { return isSuite(others, s.Name) })
}

// askedSince returns the suites among left that were asked for while the others
// ran, and says so. None start once the suites were ended early.
func askedSince(w io.Writer, left []E2ESuite, config E2EConfig) []E2ESuite {
	if steps.endedSuites() != "" {
		return nil
	}
	var since []E2ESuite
	for _, suite := range left {
		if config.asksFor(suite.Name) {
			printE2EDecision(w, suite, e2eDecision{runs: true, reason: askedReason})
			since = append(since, suite)
		}
	}
	return since
}

// closeOnDemand says that the on-demand suites in left did not run, now that
// asking for one comes too late.
func closeOnDemand(w io.Writer, left []E2ESuite) {
	for _, suite := range left {
		if suite.OnDemand {
			printE2EDecision(w, suite, e2eDecision{reason: notAskedReason})
		}
	}
}
