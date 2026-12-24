package main

import (
	"fmt"
	"io"
	"runtime"
	"slices"
	"strings"
)

// waits returns what the suite waits for on goos, and whether that is its own
// list for that system (StartAfterOn), which replaces the check's startAfter.
func (s E2ESuite) waits(goos string) (names []string, own bool) {
	if names, own = s.StartAfterOn[goos]; own {
		return names, true
	}
	return s.StartAfter, false
}

// startChecks lets each suite wait for the run's other checks itself.
type startChecks struct {
	signals *checkSignals
	// startAfter is e2eConfig.startAfter, for the suites without their own list.
	startAfter []string
}

// suitesStartApart reports whether a suite this run may start has an order of
// its own for goos, going by its paths. Then each suite waits for itself; otherwise the check waits
// as a whole.
func suitesStartApart(config E2EConfig, files []string, all bool, goos string) bool {
	named, err := onlyNamedSuites(config.Suites, config.Only)
	if err != nil {
		return false
	}
	return slices.ContainsFunc(named, func(s E2ESuite) bool {
		if len(s.OS) > 0 && !slices.Contains(s.OS, goos) {
			return false
		}
		_, own := s.waits(goos)
		return own && (all || s.OnDemand || config.asksFor(s.Name) || s.files().Reason(files).Runs())
	})
}

// waitForTurn blocks until what the suite waits for has finished, saying what
// that is: other suites that run in this invocation (those in done), and, when
// the suites start apart, checks. It holds no lock or slot while it waits, and
// gives up when the suites are ended early.
func waitForTurn(w io.Writer, suite E2ESuite, config E2EConfig, done map[string]chan struct{}) {
	names, own := suite.waits(runtime.GOOS)
	var waiting []string
	var finished []<-chan struct{}
	for _, name := range names {
		if ch, ok := done[name]; ok {
			waiting = append(waiting, name)
			finished = append(finished, ch)
		}
	}
	if config.startChecks != nil {
		checks := config.startChecks.startAfter
		if own {
			checks = slices.DeleteFunc(slices.Clone(names), func(name string) bool { return isSuite(config.Suites, name) })
		}
		for _, key := range config.startChecks.signals.running(checks) {
			waiting = append(waiting, key)
			finished = append(finished, config.startChecks.signals.finished(key))
		}
	}
	if len(waiting) == 0 {
		return
	}
	_, _ = fmt.Fprintf(w, "  ⏸ %s starts after: %s\n", shownAs(e2eStepName(suite)), strings.Join(waiting, ", "))
	for _, ch := range finished {
		select {
		case <-ch:
		case <-steps.suitesEnded():
			return
		}
	}
}

func isSuite(suites []E2ESuite, name string) bool {
	return slices.ContainsFunc(suites, func(s E2ESuite) bool { return s.Name == name })
}

// validateStartAfterOn checks each suite's startAfterOn: systems Go knows, and
// names that are suites listed before it or checks. It needs parallel: suites
// that run one after another cannot start apart.
func validateStartAfterOn(config E2EConfig) error {
	systems := []string{"darwin", "linux", "windows"}
	for index, suite := range config.Suites {
		where := fmt.Sprintf("e2eConfig.suites: %s startAfterOn", suite.Name)
		if len(suite.StartAfterOn) > 0 && !config.Parallel {
			return fmt.Errorf("%s: needs e2eConfig.parallel", where)
		}
		for goos, names := range suite.StartAfterOn {
			if !slices.Contains(systems, goos) {
				return fmt.Errorf("%s: %q is not one of %s", where, goos, strings.Join(systems, ", "))
			}
			for _, name := range names {
				if isSuite(config.Suites[:index], name) {
					continue
				}
				if isSuite(config.Suites, name) {
					return fmt.Errorf("%s: %q is not a suite listed before %s", where, name, suite.Name)
				}
				if validateStartAfter([]string{name}) != nil {
					return fmt.Errorf("%s: %q is neither a suite listed before %s nor a check", where, name, suite.Name)
				}
			}
		}
	}
	return nil
}
