package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/milehighideas/claude-hooks/internal/checknames"
	"github.com/milehighideas/claude-hooks/internal/proctree"
)

// E2EConfig configures the end-to-end test check.
type E2EConfig struct {
	// Suites are the end-to-end suites; each runs when its paths change.
	Suites []E2ESuite `json:"suites"`
	// Ignore are patterns of files that never run a suite although they are
	// under its paths, for every suite (checknames.SuiteFiles.Ignore).
	Ignore []string `json:"ignore,omitempty"`
	// LockFile serializes suites across every repo and worktree on the
	// machine, since suites usually bind fixed ports. Defaults to
	// ~/.local/state/claude-hooks/e2e.lock.
	LockFile string `json:"lockFile"`
	// Slots lets this many suites run at once, machine-wide. Each run holds
	// one slot (1..Slots, a lock file next to LockFile named
	// e2e-slot-<n>.lock) and gets its number in E2E_SLOT, from which the
	// suite derives its own ports, simulator and so on. 0 (the default)
	// keeps the single machine-wide lock and sets no E2E_SLOT.
	Slots int `json:"slots"`
	// LockWaitSeconds is how long each suite waits for a lock or slot before
	// it fails. Waiting is not the suite's fault and says nothing about the
	// commit, so this is only a safety net. Defaults to 6 hours.
	LockWaitSeconds int `json:"lockWaitSeconds"`
	// CachePasses skips a suite that already passed, on this machine, with
	// the same config and the same staged content under its paths. Passes
	// are kept next to LockFile, in e2e-passes/, for 30 days, and recorded
	// whether or not this is set, so --publish-e2e-passes can report them.
	// --all-files runs never use or record them.
	CachePasses bool `json:"cachePasses"`
	// Parallel starts every affected suite at once instead of one after
	// another. Each suite still takes its own slot, so it needs Slots of at
	// least the number of suites to actually overlap; with fewer, the extra
	// suites wait for a slot.
	// Failures are reported in config order. Default: false.
	Parallel bool `json:"parallel,omitempty"`
	// StartAfter holds the e2e check back until these checks (feature names,
	// e.g. "tests", "convexValidation") have finished, so the suites do not
	// compete with them for CPU. Only checks running in this invocation are
	// waited for; a failing one still lets e2e start. Empty: start at once.
	StartAfter []string `json:"startAfter,omitempty"`
	// startChecks is set when the suites wait for the other checks themselves
	// (suitesStartApart).
	startChecks *startChecks
	// EndOnFailure ends the running suites, and starts no other, once another
	// check that blocks the commit has failed. They show as ended, not failed,
	// and record no pass. A suite that fails ends nothing: what the others find
	// is still of use. Default: false.
	EndOnFailure bool `json:"endOnFailure,omitempty"`
	// Only limits the run to the suites with these names (--e2e-suites);
	// empty means every suite. Not read from .pre-commit.json.
	Only []string `json:"-"`
	// With names the suites asked for with --with-e2e. Not read from
	// .pre-commit.json.
	With []string `json:"-"`
}

// withNamedSuites returns config limited to the comma-separated suite names
// in names, or config unchanged when names is empty. checkE2E rejects a name
// no suite has.
func withNamedSuites(config E2EConfig, names string) E2EConfig {
	for _, name := range strings.Split(names, ",") {
		if name = strings.TrimSpace(name); name != "" {
			config.Only = append(config.Only, name)
		}
	}
	return config
}

// onlyNamedSuites keeps the suites named in only, in config order, or every
// suite when only is empty. A name no suite has is an error, so a typo in a
// workflow fails instead of silently testing nothing.
func onlyNamedSuites(suites []E2ESuite, only []string) ([]E2ESuite, error) {
	if len(only) == 0 {
		return suites, nil
	}
	var kept []E2ESuite
	for _, name := range only {
		if !slices.ContainsFunc(suites, func(s E2ESuite) bool { return s.Name == name }) {
			return nil, fmt.Errorf("no e2e suite named %q in e2eConfig.suites", name)
		}
	}
	for _, suite := range suites {
		if slices.Contains(only, suite.Name) {
			kept = append(kept, suite)
		}
	}
	return kept, nil
}

// E2ESuite is one end-to-end suite and the files that trigger it.
type E2ESuite struct {
	// Name identifies the suite: its report folder, passes, GitHub status,
	// skips and past timings go by it. It is also shown, without a Label.
	Name string `json:"name"`
	// Label is what is shown for the suite instead of its name, such as "iOS"
	// for the suite "mobile". It changes nothing but what people read.
	Label string `json:"label,omitempty"`
	// Group puts the suite in a group with others, such as "mobile" for an iOS
	// and an Android one. The commit queue dashboard skips a group in one click.
	Group string `json:"group,omitempty"`
	// Paths are repo-relative directories or files; a staged file under one of
	// the directories, or equal to one of the files (a root package.json or
	// lockfile, say), runs the suite. Every suite runs under --all-files.
	Paths []string `json:"paths"`
	// Ignore adds this suite's own patterns to the config's. Loading the
	// config puts both here, so the suite's pass key covers them.
	Ignore []string `json:"ignore,omitempty"`
	// Inputs is a command that lists what the suite tests in a git tree, given
	// as its last argument: "<name>\t<digest>" per line, a name being a file or
	// "<file>#<part>". When a staged file is under Paths, the suite runs only if
	// the lists of HEAD and of what is staged differ, and its passes go by the
	// list instead of by all that Paths hold. When the command fails, Paths
	// decide. Empty: Paths decide.
	Inputs []string `json:"inputs,omitempty"`
	// OnDemand keeps the suite out of a commit unless someone asks for it: with
	// --with-e2e, or through the commit queue (commit-queue with-e2e, or its
	// dashboard). Then it runs whatever the commit changed. --all-files runs it
	// only when --e2e-suites names it.
	OnDemand bool `json:"onDemand,omitempty"`
	// Dir is the working directory for Command, relative to the repo root.
	Dir string `json:"dir"`
	// Command and Args run the suite, e.g. "bunx" ["playwright", "test"].
	Command string   `json:"command"`
	Args    []string `json:"args"`
	// Env adds environment variables for the suite (e.g. CI=true).
	Env map[string]string `json:"env"`
	// OS limits the suite to these operating systems (runtime.GOOS values,
	// e.g. ["darwin"] for an iOS simulator suite). Empty means any.
	OS []string `json:"os"`
	// TimeoutSeconds kills the suite and everything it started after this
	// long. Defaults to 900.
	TimeoutSeconds int `json:"timeoutSeconds"`
	// BuildTimeoutSeconds gives the suite's build a limit of its own, so that
	// a slow first build does not use up the time of the tests. The suite
	// creates the file named in E2E_BUILD_DONE when it is built, and
	// TimeoutSeconds counts from then on. The two together are the most the
	// suite can take. 0 (the default): TimeoutSeconds covers it all.
	BuildTimeoutSeconds int `json:"buildTimeoutSeconds,omitempty"`
	// Artifacts are files or folders, relative to Dir, that the suite
	// leaves behind (Playwright's "test-results", a Maestro output folder).
	// When the suite fails they are copied into its report folder under
	// artifacts/, so the commit queue dashboard can show the screenshots
	// of that run after the next run has overwritten them.
	Artifacts []string `json:"artifacts,omitempty"`
	// StartAfter holds this suite, under Parallel, until the named suites
	// have finished (pass or fail), so two heavy suites on one machine do not
	// compete for CPU. It may name only suites listed before this one, which
	// is also the order sequential runs use. A named suite that is not
	// running in this invocation is not waited for.
	StartAfter []string `json:"startAfter,omitempty"`
	// StartAfterOn replaces, on the systems it names (runtime.GOOS values),
	// both StartAfter and the config's startAfter for this suite. It names
	// suites listed before this one and checks; an empty list starts the
	// suite at once. Needs Parallel. For a machine where two suites do not
	// compete, such as a Linux runner whose emulator is on another host.
	StartAfterOn map[string][]string `json:"startAfterOn,omitempty"`
}

const (
	defaultE2ETimeoutSeconds  = 900
	defaultE2ELockWaitSeconds = 6 * 60 * 60
)

// e2eStepName names a suite's step in the compact log. It starts with the
// "End-to-end tests" check's name, so the queue dashboard shows each suite as
// its own line nested under that check, as it does "Tests web" under "Tests".
func e2eStepName(suite E2ESuite) string {
	return e2eCheckName + " " + suite.Name
}

// e2eCheckName is the step name of the whole check.
const e2eCheckName = checknames.EndToEnd

// e2eRun is what every suite in one check shares.
type e2eRun struct {
	// changedFiles is the path of a file listing the staged files, one per
	// line, or "" under --all-files.
	changedFiles string
	// passTree is the staged tree that passes are recorded against, or ""
	// under --all-files.
	passTree string
	// usePasses skips a suite with a recorded pass (CachePasses).
	usePasses bool
}

// checkE2E runs each affected suite, in turn or with Parallel all at once,
// holding the machine-wide e2e lock (or a slot) for each one, and fails if any
// suite fails or times out. Each suite gets its own start and status line on w.
// A suite asked for while they run is run after them.
func checkE2E(w io.Writer, files []string, all bool, config E2EConfig) error {
	named, err := onlyNamedSuites(config.Suites, config.Only)
	if err != nil {
		return err
	}
	if _, err := onlyNamedSuites(config.Suites, config.With); err != nil {
		return err
	}
	staged := ""
	if !all && slices.ContainsFunc(named, func(s E2ESuite) bool { return len(s.Inputs) > 0 }) {
		// Without it, the suites go by their paths.
		staged, _ = stagedTree()
	}
	here := suitesOn(named, runtime.GOOS)
	suites := decideSuites(w, files, here, all, staged, config)
	left := suitesNotIn(here, suites)

	var failures []string
	for len(suites) > 0 {
		failed, err := runSuites(w, suites, files, all, config)
		if err != nil {
			return err
		}
		failures = append(failures, failed...)
		suites = askedSince(w, left, config)
		left = suitesNotIn(left, suites)
	}
	closeOnDemand(w, left)
	if len(failures) > 0 {
		printReportHint("e2e/")
		return fmt.Errorf("end-to-end tests failed:\n  %s", strings.Join(failures, "\n  "))
	}
	return nil
}

// runSuites runs suites, which start together, and says which failed.
func runSuites(w io.Writer, suites []E2ESuite, files []string, all bool, config E2EConfig) ([]string, error) {
	run, cleanup, err := newE2ERun(files, all, config)
	if err != nil {
		return nil, err
	}
	defer cleanup()

	var errs []error
	if config.Parallel {
		errs = runSuitesParallel(w, suites, config, run)
	} else {
		errs = runSuitesSequential(w, suites, config, run)
	}
	var failures []string
	for index, err := range errs {
		if err != nil {
			failures = append(failures, fmt.Sprintf("%s: %v", suites[index].shown(), err))
		}
	}
	return failures, nil
}

// runSuitesSequential runs each suite after the previous one ends and
// returns their errors in suites order.
func runSuitesSequential(w io.Writer, suites []E2ESuite, config E2EConfig, run e2eRun) []error {
	errs := make([]error, len(suites))
	for index, suite := range suites {
		errs[index] = runOrSkipSuite(w, suite, config, run)
	}
	return errs
}

// runSuitesParallel starts every suite at once, except that each first
// waits for its turn (waitForTurn), and returns their errors in suites order once all of them have finished.
// Writes to w are serialized so lines from different suites never interleave
// mid-line.
func runSuitesParallel(w io.Writer, suites []E2ESuite, config E2EConfig, run e2eRun) []error {
	shared := &lockedWriter{w: w}
	errs := make([]error, len(suites))
	done := make(map[string]chan struct{}, len(suites))
	for _, suite := range suites {
		done[suite.Name] = make(chan struct{})
	}
	var wg sync.WaitGroup
	for index, suite := range suites {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer close(done[suite.Name])
			waitForTurn(shared, suite, config, done)
			errs[index] = runOrSkipSuite(shared, suite, config, run)
		}()
	}
	wg.Wait()
	return errs
}

// validateSuiteStartAfter rejects a suite's startAfter names that are not
// suites listed before it: a typo would otherwise wait for nothing, and only
// earlier suites keep the order acyclic and the same as a sequential run.
func validateSuiteStartAfter(suites []E2ESuite) error {
	for index, suite := range suites {
		for _, name := range suite.StartAfter {
			earlier := slices.ContainsFunc(suites[:index], func(s E2ESuite) bool { return s.Name == name })
			if !earlier {
				return fmt.Errorf("e2eConfig.suites: %s startAfter: %q is not a suite listed before %s", suite.Name, name, suite.Name)
			}
		}
	}
	return nil
}

// lockedWriter serializes writes to w across goroutines.
type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

// newE2ERun, unless all is set, writes the changed-file list and snapshots the
// staged tree for the pass record. cleanup removes the list.
func newE2ERun(files []string, all bool, config E2EConfig) (e2eRun, func(), error) {
	run := e2eRun{usePasses: config.CachePasses}
	cleanup := func() {}
	if !all {
		path, err := writeChangedFiles(files)
		if err != nil {
			return run, cleanup, err
		}
		run.changedFiles = path
		cleanup = func() { _ = os.Remove(path) }
	}
	if !all {
		tree, err := stagedTree()
		if err != nil {
			return run, cleanup, err
		}
		run.passTree = tree
	}
	return run, cleanup, nil
}

// writeChangedFiles writes files, one per line, to a temp file for the
// suites to read through E2E_CHANGED_FILES.
func writeChangedFiles(files []string) (string, error) {
	file, err := os.CreateTemp("", "e2e-changed-*.txt")
	if err != nil {
		return "", fmt.Errorf("create changed-files list: %w", err)
	}
	defer func() { _ = file.Close() }()
	for _, name := range files {
		if _, err := fmt.Fprintln(file, name); err != nil {
			return "", fmt.Errorf("write changed-files list: %w", err)
		}
	}
	return file.Name(), nil
}

// runOrSkipSuite runs one suite and writes its report, or with a recorded
// pass for the same inputs, prints it as skipped instead.
func runOrSkipSuite(w io.Writer, suite E2ESuite, config E2EConfig, run e2eRun) error {
	key, err := suitePassKey(suite, run)
	if err != nil {
		return err
	}
	store := e2ePassStore(config)
	if run.usePasses && !config.asksFor(suite.Name) && key != "" && passedBefore(store, key) {
		printStartTo(w, e2eStepName(suite))
		printStatusTo(w, e2eStepName(suite), true, "skipped")
		if !compactMode() {
			_, _ = fmt.Fprintf(w, "   %s passed before on the same content; skipped\n", suite.shown())
		}
		_ = writeAppRunReport("e2e", e2eReportName(suite), "End-to-end: "+suite.shown(),
			"Skipped: this suite passed before on the same config and staged content.", false)
		return nil
	}

	if !compactMode() {
		_, _ = fmt.Fprintf(w, "   Running %s end-to-end tests...\n", suite.shown())
	}
	output, err := runE2ESuite(w, suite, config, run)
	if !compactMode() {
		_, _ = fmt.Fprint(w, output)
	}
	if errors.Is(err, errStepSkipped) {
		// beginStep printed the status when the skip came before the
		// start; a skip mid-run still needs one.
		if output != "" || steps.wasSkipped(e2eStepName(suite)) {
			printStatusTo(w, e2eStepName(suite), true, "skipped")
			printSkippedOnRequest(w, e2eStepName(suite))
		}
		_ = writeAppRunReport("e2e", e2eReportName(suite), "End-to-end: "+suite.shown(), "Skipped on request (commit-queue skip).", false)
		return nil
	}
	if errors.Is(err, errSuiteEnded) {
		reportEndedSuite(w, suite, output)
		return nil
	}
	printStatusTo(w, e2eStepName(suite), err == nil, suiteFailureDetail(err))
	title := "End-to-end: " + suite.shown()
	if err == nil {
		_ = writeAppRunReport("e2e", e2eReportName(suite), title, output, false)
	} else {
		writeFailedSuiteReport("e2e", e2eReportName(suite), title, output, err)
		if copyErr := copyE2EArtifacts(suite); copyErr != nil && !compactMode() {
			_, _ = fmt.Fprintf(w, "   could not keep %s artifacts: %v\n", suite.shown(), copyErr)
		}
	}
	if err == nil && key != "" {
		_ = recordPass(store, key, suite)
	}
	return err
}

// suitePassKey is the suite's pass-record key, or "" under --all-files.
func suitePassKey(suite E2ESuite, run e2eRun) (string, error) {
	if run.passTree == "" {
		return "", nil
	}
	return e2ePassKey(suite, run.passTree)
}

// E2ESlotEnv names the variable that tells a suite which slot it holds.
const E2ESlotEnv = "E2E_SLOT"

// E2EChangedFilesEnv names the variable holding the path of the staged-file
// list. It is unset under --all-files, which means: run everything.
const E2EChangedFilesEnv = "E2E_CHANGED_FILES"

// E2EBuildDoneEnv names the variable holding the path of a file that the suite
// creates once it is built (E2ESuite.BuildTimeoutSeconds).
const E2EBuildDoneEnv = "E2E_BUILD_DONE"

// runE2ESuite waits for the e2e lock (or a free slot), then prints the
// suite's start line and runs it with its timeout. The start comes after the
// wait so the suite's time on the dashboard is its run, not its queue.
func runE2ESuite(w io.Writer, suite E2ESuite, config E2EConfig, run e2eRun) (string, error) {
	paths := e2eLockPaths(config)
	lock, index, err := waitForE2ELockUnlessSkipped(w, paths, time.Now().Add(e2eLockWait(config)), e2eStepName(suite))
	if errors.Is(err, errStepSkipped) {
		// Asked while waiting for the lock: print it as skipped, as
		// beginStep does for a skip that came before the start.
		beginStep(w, e2eStepName(suite))
		return "", errStepSkipped
	}
	if err != nil {
		return "", err
	}
	defer func() { _ = lock.Close() }()
	if !beginStep(w, e2eStepName(suite)) {
		return "", errStepSkipped
	}

	extra := map[string]string{}
	if config.Slots > 0 {
		extra[E2ESlotEnv] = strconv.Itoa(index + 1)
	}
	if run.changedFiles != "" {
		extra[E2EChangedFilesEnv] = run.changedFiles
	}
	timeout := time.Duration(suite.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = defaultE2ETimeoutSeconds * time.Second
	}
	step := e2eStepName(suite)
	return steps.runAgainIfPaused(step, func() (string, error) {
		dir, err := os.MkdirTemp("", "e2e-suite-")
		if err != nil {
			return "", fmt.Errorf("create a place for %s: %w", E2EWaitingEnv, err)
		}
		defer func() { _ = os.RemoveAll(dir) }()
		limit := suiteLimit{
			tests:    timeout,
			build:    time.Duration(suite.BuildTimeoutSeconds) * time.Second,
			waiting:  filepath.Join(dir, "waiting"),
			mostWait: e2eLockWait(config),
		}
		extra[E2EWaitingEnv] = limit.waiting
		if limit.build > 0 {
			limit.built = filepath.Join(dir, "done")
			extra[E2EBuildDoneEnv] = limit.built
		}
		return runWithTimeout(step, suite.Dir, withEnv(suite.Env, extra), limit, suite.Command, suite.Args...)
	})
}

// withEnv returns a copy of env with extra added over it.
func withEnv(env, extra map[string]string) map[string]string {
	merged := make(map[string]string, len(env)+len(extra))
	for key, value := range env {
		merged[key] = value
	}
	for key, value := range extra {
		merged[key] = value
	}
	return merged
}

// timeoutGrace is how long a timed-out suite gets to stop its servers.
const timeoutGrace = 10 * time.Second

// runWithTimeout runs a command in dir with extra env, capturing its output.
// Past the timeout it ends the command with everything it started, so servers
// (a dev server, a database) do not outlive it: SIGTERM first, then SIGKILL
// after timeoutGrace.
//
// When step is set, the command is tracked under it, so a skip that arrives
// while it runs ends it and returns errStepSkipped.
func runWithTimeout(step, dir string, env map[string]string, limit suiteLimit, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	if errors.Is(cmd.Err, exec.ErrDot) {
		cmd.Err = nil
	}
	cmd.Dir = dir
	cmd.Env = suiteEnviron(env)
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	startInOwnProcessGroup(cmd)

	untrack, err := steps.start(step, cmd)
	if err != nil {
		return "", fmt.Errorf("start %s: %w", name, err)
	}
	defer untrack()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	finished := make(chan struct{})
	defer close(finished)

	select {
	case err := <-done:
		// A helper of a server the suite closed may still run, one more after
		// every run.
		proctree.EndGroup(cmd.Process.Pid, timeoutGrace)
		if step != "" && steps.wasSkipped(step) {
			return stripANSI(output.String()), errStepSkipped
		}
		if steps.suiteWasEnded(step) {
			return stripANSI(output.String()), errSuiteEnded
		}
		return stripANSI(output.String()), err
	case timeout := <-limit.expired(finished):
		proctree.End([]int{cmd.Process.Pid}, timeoutGrace)
		timeout.exit = <-done
		text := stripANSI(output.String())
		timeout.progress = testProgress(text)
		return text, timeout
	}
}

// e2eLockPaths is the single lock file, or with Slots set, one file per slot
// next to it: e2e.lock becomes e2e-slot-1.lock, e2e-slot-2.lock and so on.
func e2eLockPaths(config E2EConfig) []string {
	path := e2eLockPath(config)
	if config.Slots <= 0 {
		return []string{path}
	}
	base := strings.TrimSuffix(path, filepath.Ext(path))
	paths := make([]string, config.Slots)
	for index := range paths {
		paths[index] = fmt.Sprintf("%s-slot-%d.lock", base, index+1)
	}
	return paths
}

func e2eLockPath(config E2EConfig) string {
	if config.LockFile != "" {
		return config.LockFile
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(os.TempDir(), "claude-hooks-e2e.lock")
	}
	return filepath.Join(home, ".local", "state", "claude-hooks", "e2e.lock")
}

func e2eLockWait(config E2EConfig) time.Duration {
	if config.LockWaitSeconds > 0 {
		return time.Duration(config.LockWaitSeconds) * time.Second
	}
	return defaultE2ELockWaitSeconds * time.Second
}

// e2eReportName is the suite's report folder name.
func e2eReportName(suite E2ESuite) string {
	return suiteReportName(suite.Name)
}

// suiteReportName is the report folder of a suite named name: the name,
// lowercased and hyphenated.
func suiteReportName(name string) string {
	return strings.ReplaceAll(strings.ToLower(strings.TrimSpace(name)), " ", "-")
}
