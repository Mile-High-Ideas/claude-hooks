package main

import (
	"fmt"
	"io"
	"slices"
	"strings"
)

// stepLabels maps the step name of each e2e suite with a label to what is shown
// for it. The name stays the step's identity everywhere: skips, passes, GitHub
// statuses, startAfter and past timings go by it.
var stepLabels = map[string]string{}

// registerSuiteLabels sets stepLabels from the config. Call it once per run,
// before any check starts.
func registerSuiteLabels(suites []E2ESuite) {
	stepLabels = map[string]string{}
	for _, suite := range suites {
		if suite.Label != "" {
			stepLabels[e2eStepName(suite)] = e2eCheckName + " " + suite.Label
		}
	}
}

// shownAs is how a step is printed: its label, else its name.
func shownAs(step string) string {
	if label, ok := stepLabels[step]; ok {
		return label
	}
	return step
}

// shown is how the suite is called in messages.
func (s E2ESuite) shown() string {
	if s.Label != "" {
		return s.Label
	}
	return s.Name
}

// printSuiteLabels says which suite each label stands for, before any line that
// uses one. The dashboard reads it to tell which step such a line is about.
func printSuiteLabels(w io.Writer, suites []E2ESuite) {
	for _, suite := range suites {
		if step := e2eStepName(suite); shownAs(step) != step {
			stepLine(w, "  ℹ %s is labelled: %s\n", step, shownAs(step))
		}
	}
}

// validateSuiteLabels rejects a label that could be taken for another suite, or
// that would break the line it is printed on.
func validateSuiteLabels(suites []E2ESuite) error {
	for index, suite := range suites {
		label := suite.Label
		if label == "" {
			continue
		}
		if strings.TrimSpace(label) != label || strings.ContainsAny(label, "\r\n()") {
			return fmt.Errorf("e2eConfig.suites: %s: label %q must be one line without brackets or spaces around it", suite.Name, label)
		}
		if slices.ContainsFunc(suites, func(s E2ESuite) bool { return s.Name == label && s.Name != suite.Name }) ||
			slices.ContainsFunc(suites[:index], func(s E2ESuite) bool { return s.Label == label }) {
			return fmt.Errorf("e2eConfig.suites: %s: label %q already stands for another suite", suite.Name, label)
		}
	}
	return nil
}
