package main

import (
	"regexp"
	"strconv"
	"strings"
)

// What e2e suites print about a failure. Playwright numbers the details of each
// failed or flaky test, then lists the names under "2 failed" and "1 flaky".
// Maestro has a line per flow.
var (
	playwrightDetail  = regexp.MustCompile(`^  \d+\) (.+?)[ ─]*$`)
	playwrightSummary = regexp.MustCompile(`^  (\d+) (failed|flaky|passed|skipped|interrupted|did not run)\b`)
	maestroFailed     = regexp.MustCompile(`^\[Failed\] `)
	buildFailed       = regexp.MustCompile(`(?m)^(?:\*\* (?:BUILD|ARCHIVE|TEST) FAILED \*\*|FAILURE: Build failed|BUILD FAILED\b)`)
	compilerError     = regexp.MustCompile(`(?:^|\s)(?:fatal )?error: `)
)

// maxBuildErrors is how many errors of a failed build its findings show.
const maxBuildErrors = 40

// e2eFindings picks out of a failed suite's output what blocks the commit: the
// tests that failed, or else the build that did. A build's warnings, and other
// lines with "error" in them, are only in the full report. With neither it is
// the end of the output, as one finding.
func e2eFindings(output string) (body string, count int) {
	lines := strings.Split(strings.TrimRight(output, "\n"), "\n")
	details, failed := playwrightFailures(lines)
	flows := matching(lines, maestroFailed, len(lines))
	if failed+len(flows) > 0 {
		return strings.Join(append(details, flows...), "\n") + "\n", failed + len(flows)
	}
	if buildFailed.MatchString(output) {
		return "The build failed:\n\n" + strings.Join(buildErrors(lines), "\n") + "\n", 1
	}
	return outputEnd(lines), 1
}

// outputEnd is the end of a suite's output, for a failure nothing else explains.
func outputEnd(lines []string) string {
	return "The end of its output:\n\n" + strings.Join(lines[max(0, len(lines)-timeoutTail):], "\n") + "\n"
}

// playwrightFailures returns the details of the failed tests, without those of
// flaky ones, which passed in the end, and how many failed.
func playwrightFailures(lines []string) (details []string, failed int) {
	var names []string
	section := ""
	for _, line := range lines {
		if m := playwrightSummary.FindStringSubmatch(line); m != nil {
			if section = m[2]; section == "failed" {
				failed, _ = strconv.Atoi(m[1])
			}
			continue
		}
		if name := strings.Trim(line, " ─"); section == "failed" && strings.HasPrefix(line, "    ") && name != "" {
			names = append(names, name)
		}
	}
	if failed == 0 {
		return nil, 0
	}
	in := false
	for _, line := range lines {
		if m := playwrightDetail.FindStringSubmatch(line); m != nil {
			in = startsWithAny(m[1], names)
		} else if playwrightSummary.MatchString(line) {
			in = false
		}
		if in {
			details = append(details, line)
		}
	}
	if len(details) == 0 {
		details = names
	}
	return details, failed
}

// startsWithAny reports whether a detail's title is of one of names. It may go on
// with the step that failed.
func startsWithAny(title string, names []string) bool {
	for _, name := range names {
		if strings.HasPrefix(title, name) {
			return true
		}
	}
	return false
}

// buildErrors is why a build failed: what Gradle says went wrong, or the
// compiler's errors.
func buildErrors(lines []string) []string {
	var out []string
	in := false
	for _, line := range lines {
		switch {
		case strings.HasPrefix(line, "* What went wrong:"):
			in = true
		case strings.HasPrefix(line, "* Try:"):
			in = false
		}
		if in {
			out = append(out, line)
		}
	}
	if out = append(out, matching(lines, compilerError, maxBuildErrors)...); len(out) == 0 {
		return lines[max(0, len(lines)-timeoutTail):]
	}
	return out
}

func matching(lines []string, pattern *regexp.Regexp, most int) []string {
	var out []string
	for _, line := range lines {
		if len(out) < most && pattern.MatchString(line) {
			out = append(out, line)
		}
	}
	return out
}
