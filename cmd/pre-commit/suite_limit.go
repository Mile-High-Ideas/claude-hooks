package main

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"
)

// suiteLimit is how long a suite may take.
type suiteLimit struct {
	// tests is the limit of the whole suite, or with build, of what follows
	// its build.
	tests time.Duration
	// build, when above zero, is the limit of the suite's build. It ends when
	// the suite creates the file built.
	build time.Duration
	built string
	// waiting is the file the suite keeps while it waits for something shared
	// (E2EWaitingEnv), and mostWait the most time that this leaves out.
	waiting  string
	mostWait time.Duration
}

// errSuiteTimeout is a suite that ran into one of its limits.
type errSuiteTimeout struct {
	after    time.Duration
	setting  string
	building bool
	// progress is how far it got, from its output.
	progress string
	// exit is how its command ended once it was told to.
	exit error
}

func (e *errSuiteTimeout) Unwrap() error { return e.exit }

func (e *errSuiteTimeout) Error() string {
	doing := ""
	if e.building {
		doing = " building"
	}
	return fmt.Sprintf("timed out after %s%s (limit %s): %s", shortDuration(e.after), doing, e.setting, e.progress)
}

// shortDuration is d without its zero parts: "30m", "1h30m", "45s".
func shortDuration(d time.Duration) string {
	text := d.String()
	if strings.HasSuffix(text, "m0s") {
		text = strings.TrimSuffix(text, "0s")
	}
	if strings.HasSuffix(text, "h0m") {
		text = strings.TrimSuffix(text, "0m")
	}
	return text
}

// expired delivers the limit a suite ran into. It stops watching when finished
// closes. Time spent paused or waiting counts towards neither limit.
func (l suiteLimit) expired(finished <-chan struct{}) <-chan *errSuiteTimeout {
	out := make(chan *errSuiteTimeout, 1)
	waited := &waitClock{path: l.waiting, most: l.mostWait}
	waited.watch(finished)
	go func() {
		if l.build > 0 && !l.waitForBuild(finished, out, waited) {
			return
		}
		select {
		case <-finished:
		case <-pauseAwareTimeout(finished, l.tests, waited):
			out <- &errSuiteTimeout{after: l.tests, setting: "timeoutSeconds"}
		}
	}()
	return out
}

// waitForBuild returns true once the build is done, or false when the suite
// finished or the build ran into its limit, which it delivers on out.
func (l suiteLimit) waitForBuild(finished <-chan struct{}, out chan<- *errSuiteTimeout, waited *waitClock) bool {
	stop := make(chan struct{})
	defer close(stop)
	expired := pauseAwareTimeout(stop, l.build, waited)
	ticker := time.NewTicker(min(time.Second, max(l.build/20, 10*time.Millisecond)))
	defer ticker.Stop()
	for {
		select {
		case <-finished:
			return false
		case <-expired:
			out <- &errSuiteTimeout{after: l.build, setting: "buildTimeoutSeconds", building: true}
			return false
		case <-ticker.C:
			if _, err := os.Stat(l.built); err == nil {
				return true
			}
		}
	}
}

// Lines that tell of one test's result: Maestro's and Playwright's list.
var (
	testPassedLine = regexp.MustCompile(`(?m)^\s*(?:\[Passed\] |✓\s+\d+ )`)
	testFailedLine = regexp.MustCompile(`(?m)^\s*(?:\[Failed\] |[✘✗]\s+\d+ )`)
)

// testProgress says how many tests output has results of.
func testProgress(output string) string {
	passed := len(testPassedLine.FindAllString(output, -1))
	failed := len(testFailedLine.FindAllString(output, -1))
	if passed+failed == 0 {
		return "no test had finished"
	}
	tests := "tests"
	if passed == 1 {
		tests = "test"
	}
	if failed == 0 {
		return fmt.Sprintf("%d %s passed, none failed", passed, tests)
	}
	return fmt.Sprintf("%d %s passed, %d failed", passed, tests, failed)
}

// suiteFailureDetail is what a failed suite's status line says besides its name.
func suiteFailureDetail(err error) string {
	var timeout *errSuiteTimeout
	if errors.As(err, &timeout) {
		return timeout.Error()
	}
	return ""
}

// timeoutTail is how many lines of a timed-out suite's output its findings have.
const timeoutTail = 40

// writeFailedSuiteReport writes a failed suite's report with the reason first,
// above the raw output. The findings of one that ran out of time are that and
// the end of its output: lines with "error" in them, as a build has by the
// thousand, are not why it failed. Those of an e2e suite are what e2eFindings
// picks.
func writeFailedSuiteReport(subdir, folder, title, output string, err error) {
	if reportDir == "" {
		return
	}
	full, _ := runReportContent(title, folder, fmt.Sprintf("%v\n\n%s", err, output), true)
	pick := extractErrorLines
	if subdir == "e2e" {
		pick = e2eFindings
	}
	body, count := pick(output)
	var timeout *errSuiteTimeout
	if errors.As(err, &timeout) {
		body, count = outputEnd(strings.Split(strings.TrimRight(output, "\n"), "\n")), 1
	}
	findings := findingsDoc(title, folder, max(count, 1), fmt.Sprintf("%v\n\n%s", err, body))
	_ = writeDualReport(reportDir, subdir, folder, findings, full)
}
