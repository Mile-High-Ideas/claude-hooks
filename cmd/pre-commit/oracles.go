package main

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/milehighideas/claude-hooks/internal/checknames"
)

// OraclesConfig configures the oracle test check: property tests that judge
// code against a law or a model instead of examples, kept apart from the unit
// suites because they are slower and have their own runner config.
type OraclesConfig struct {
	// Suites are the oracle suites; each runs when its paths change.
	Suites []OracleSuite `json:"suites"`
}

// OracleSuite is one oracle suite and the files that trigger it.
type OracleSuite struct {
	// Name labels the suite in output and names its report folder.
	Name string `json:"name"`
	// Paths are repo-relative directories or files; a staged file under one of
	// the directories, or equal to one of the files, runs the suite. Every
	// suite runs under --all-files.
	Paths []string `json:"paths"`
	// Dir is the working directory for Command, relative to the repo root.
	Dir string `json:"dir"`
	// Command and Args run the suite, e.g. "bun" ["run", "test:oracles"].
	Command string   `json:"command"`
	Args    []string `json:"args"`
	// Env adds environment variables for the suite, over the config's global
	// env. Pin a random seed here, so an unrelated commit cannot fail on a
	// case the last run did not draw.
	Env map[string]string `json:"env"`
	// TimeoutSeconds kills the suite and everything it started after this
	// long. Defaults to 600.
	TimeoutSeconds int `json:"timeoutSeconds"`
}

const defaultOracleTimeoutSeconds = 600

// oraclesStep is the check's step name in the compact log. Each suite's step
// starts with it, so the queue dashboard nests the suites under it.
const oraclesStep = checknames.Oracles

func oracleStepName(suite OracleSuite) string {
	return oraclesStep + " " + suite.Name
}

// validateOracles rejects a config that would turn the check on and then run
// nothing, or run something other than what was meant: no suites, a suite
// without a name, paths or a command, or two suites sharing a name.
func validateOracles(config OraclesConfig) error {
	if len(config.Suites) == 0 {
		return errors.New("oraclesConfig.suites: features.oracles is on but no suite is listed")
	}
	seen := map[string]bool{}
	for index, suite := range config.Suites {
		if strings.TrimSpace(suite.Name) == "" {
			return fmt.Errorf("oraclesConfig.suites[%d]: name is required", index)
		}
		if len(suite.Paths) == 0 {
			return fmt.Errorf("oraclesConfig.suites: %s has no paths, so it would never run", suite.Name)
		}
		if suite.Command == "" {
			return fmt.Errorf("oraclesConfig.suites: %s has no command", suite.Name)
		}
		report := suiteReportName(suite.Name)
		if seen[report] {
			return fmt.Errorf("oraclesConfig.suites: %s is listed twice", suite.Name)
		}
		seen[report] = true
	}
	return nil
}

// oracleSuitesToRun returns the suites whose paths contain a changed file, or
// every suite when all is set.
func oracleSuitesToRun(files []string, suites []OracleSuite, all bool) []OracleSuite {
	var selected []OracleSuite
	for _, suite := range suites {
		if all || slices.ContainsFunc(files, func(file string) bool { return checknames.PathsMatch(suite.Paths, file) }) {
			selected = append(selected, suite)
		}
	}
	return selected
}

// runOracles is the check as run() launches it: the affected suites, then the
// check's own status line on w, which says skipped when no suite was affected.
func runOracles(w io.Writer, files []string, all bool, config OraclesConfig, env map[string]string) error {
	if !compactMode() {
		_, _ = fmt.Fprintln(w, "================================")
		_, _ = fmt.Fprintln(w, "  ORACLES")
		_, _ = fmt.Fprintln(w, "================================")
	}
	if len(oracleSuitesToRun(files, config.Suites, all)) == 0 {
		if !compactMode() {
			_, _ = fmt.Fprintln(w, "No staged files under an oracle suite's paths")
		}
		printStatusTo(w, oraclesStep, true, "skipped")
		return nil
	}
	err := checkOracles(w, files, all, config, env)
	printStatusTo(w, oraclesStep, err == nil, "")
	return err
}

// checkOracles runs each affected suite in turn and fails if any suite fails
// or times out. Each suite gets its own start and status line on w.
func checkOracles(w io.Writer, files []string, all bool, config OraclesConfig, env map[string]string) error {
	var failures []string
	for _, suite := range oracleSuitesToRun(files, config.Suites, all) {
		if err := runOracleSuite(w, suite, env); err != nil {
			failures = append(failures, fmt.Sprintf("%s: %v", suite.Name, err))
		}
	}
	if len(failures) == 0 {
		return nil
	}
	printReportHintTo(w, "oracles/")
	return fmt.Errorf("oracle tests failed:\n  %s", strings.Join(failures, "\n  "))
}

// runOracleSuite runs one suite as its own step and writes its report. A
// suite skipped on request, before or during its run, is not a failure.
func runOracleSuite(w io.Writer, suite OracleSuite, env map[string]string) error {
	step := oracleStepName(suite)
	title := "Oracles: " + suite.Name
	folder := suiteReportName(suite.Name)
	if !beginStep(w, step) {
		_ = writeAppRunReport("oracles", folder, title, "Skipped on request (commit-queue skip).", false)
		return nil
	}
	timeout := time.Duration(suite.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = defaultOracleTimeoutSeconds * time.Second
	}

	output, err := steps.runAgainIfPaused(step, func() (string, error) {
		return runWithTimeout(step, suite.Dir, withEnv(env, suite.Env), suiteLimit{tests: timeout}, suite.Command, suite.Args...)
	})
	if !compactMode() {
		_, _ = fmt.Fprint(w, output)
	}
	if errors.Is(err, errStepSkipped) {
		printStatusTo(w, step, true, "skipped")
		printSkippedOnRequest(w, step)
		_ = writeAppRunReport("oracles", folder, title, "Skipped on request (commit-queue skip).", false)
		return nil
	}

	if err == nil {
		printStatusTo(w, step, true, "")
		_ = writeAppRunReport("oracles", folder, title, output, false)
		return nil
	}
	detail := suiteFailureDetail(err)
	if count := parseTestFailureCount(output); detail == "" && count > 0 {
		detail = fmt.Sprintf("%d failed", count)
	}
	printStatusTo(w, step, false, detail)
	writeFailedSuiteReport("oracles", folder, title, output, err)
	return err
}
