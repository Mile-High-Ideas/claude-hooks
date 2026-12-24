package main

import (
	"fmt"
	"io"
	"slices"

	"github.com/milehighideas/claude-hooks/internal/checknames"
)

// files says which changed files run the suite.
func (s E2ESuite) files() checknames.SuiteFiles {
	return checknames.SuiteFiles{Paths: s.Paths, Ignore: s.Ignore}
}

// shareE2EIgnore checks the ignore patterns and adds the config's to every
// suite's own.
func shareE2EIgnore(config *E2EConfig) error {
	if err := checknames.ValidateIgnore(config.Ignore); err != nil {
		return fmt.Errorf("e2eConfig.%w", err)
	}
	for i := range config.Suites {
		suite := &config.Suites[i]
		if err := checknames.ValidateIgnore(suite.Ignore); err != nil {
			return fmt.Errorf("e2eConfig.suites: %s: %w", suite.Name, err)
		}
		suite.Ignore = append(slices.Clone(config.Ignore), suite.Ignore...)
	}
	return nil
}

// decideSuites says for each suite whether it runs, before any of them starts,
// and returns those that do. staged is the tree of what is staged, or "" when
// it could not be read. An on-demand suite can still be asked for while the
// others run, so nothing is said of it yet (closeOnDemand).
func decideSuites(w io.Writer, files []string, suites []E2ESuite, all bool, staged string, config E2EConfig) []E2ESuite {
	var selected []E2ESuite
	for _, suite := range suites {
		decision := e2eDecision{runs: true, reason: "--all-files"}
		named := all && slices.Contains(config.Only, suite.Name)
		switch {
		case config.asksFor(suite.Name):
			decision.reason = askedReason
		case suite.OnDemand && !named:
			continue
		case !all:
			decision = decideE2E(suite, files, staged)
		}
		printE2EDecision(w, suite, decision)
		if decision.runs {
			selected = append(selected, suite)
		}
	}
	return selected
}

// printE2EDecision says why suite runs or does not. The commit-queue dashboard
// reads these lines, also from a run on a worker, and shows each on its
// suite's step.
func printE2EDecision(w io.Writer, suite E2ESuite, decision e2eDecision) {
	printSuiteLabels(w, []E2ESuite{suite})
	step := shownAs(e2eStepName(suite))
	if decision.problem != nil {
		_, _ = fmt.Fprintf(w, "  ⚠ %s goes by its paths, its inputs could not be listed: %v\n", step, decision.problem)
	}
	verb := "does not run"
	if decision.runs {
		verb = "runs for"
	}
	stepLine(w, "  ℹ %s %s: %s\n", step, verb, decision.reason)
	printChangedInputs(w, decision.changed)
}
