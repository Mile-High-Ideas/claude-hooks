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

// printE2EReasons says for each suite of this system why it runs or does not,
// before any of them starts. The commit-queue dashboard reads these lines, also
// from a run on a worker, and shows each on its suite's step.
func printE2EReasons(w io.Writer, files []string, suites []E2ESuite, all bool, goos string) {
	for _, suite := range suites {
		if len(suite.OS) > 0 && !slices.Contains(suite.OS, goos) {
			continue
		}
		reason := suite.files().Reason(files)
		switch {
		case all:
			_, _ = fmt.Fprintf(w, "  ℹ %s runs for: --all-files\n", shownAs(e2eStepName(suite)))
		case reason.Runs():
			_, _ = fmt.Fprintf(w, "  ℹ %s runs for: %s\n", shownAs(e2eStepName(suite)), reason)
		default:
			_, _ = fmt.Fprintf(w, "  ℹ %s does not run: %s\n", shownAs(e2eStepName(suite)), reason)
		}
	}
}
