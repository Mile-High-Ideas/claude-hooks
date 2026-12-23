//go:build !windows

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/milehighideas/claude-hooks/internal/commitqueue"
	"github.com/milehighideas/claude-hooks/internal/queuedash"
)

// endedE2E runs a slow suite and one that waits for it, ends them with end once
// the first is up, and returns what was printed and where passes are kept.
func endedE2E(t *testing.T, end func(control *stepControl)) (output, passes string, pid int) {
	t.Helper()
	newE2ERepo(t)("apps/portal/a.ts", "a")
	control, _ := useSteps(t)
	useReportDir(t)
	watchSteps(t)
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "pid")
	slow := shellSuite(dir, "portal", `echo "1 failed"; echo $$ > "$1/pid"; exec sleep 300`)
	slow.TimeoutSeconds = 60
	config := E2EConfig{
		LockFile: filepath.Join(dir, "e2e.lock"), Slots: 2, Parallel: true,
		Suites: []E2ESuite{slow, shellSuite(dir, "android", `touch "$1/started"`, "portal")},
	}
	result := checkE2EAsync([]string{"apps/portal/a.ts", "apps/android/b.ts"}, config)
	waitForFile(t, pidFile)
	pid = readPID(t, pidFile)
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	end(control)
	outcome := awaitE2E(t, result)
	control.ending.Wait()
	if outcome.err != nil {
		t.Errorf("checkE2E = %v; an ended suite is no failure of its own", outcome.err)
	}
	if _, err := os.Stat(filepath.Join(dir, "started")); err == nil {
		t.Error("the waiting suite started after the end")
	}
	return outcome.output, e2ePassStore(config), pid
}

func assertEndedEarly(t *testing.T, output, passes string, pid int) {
	t.Helper()
	parsed := queuedash.ParseLog(output)
	if len(parsed.Steps) != 2 {
		t.Fatalf("steps = %+v, want both suites:\n%s", parsed.Steps, output)
	}
	for _, step := range parsed.Steps {
		if step.Result != queuedash.StepEnded || step.Note == nil || *step.Note != "ended: Typecheck failed" {
			t.Errorf("%s is %s, want ended because Typecheck failed:\n%s", step.Name, step.Result, output)
		}
	}
	if left, _ := os.ReadDir(passes); len(left) != 0 {
		t.Errorf("%d passes were recorded", len(left))
	}
	if found := findingsUnder(t, reportDir); len(found) != 0 {
		t.Errorf("findings were reported: %v", found)
	}
	report, err := os.ReadFile(filepath.Join(reportDir, "e2e", "portal", "fullreport.txt"))
	if err != nil || !strings.Contains(string(report), "ENDED EARLY, because Typecheck failed") {
		t.Errorf("report: %v\n%s", err, report)
	}
	if syscall.Kill(pid, 0) == nil {
		t.Error("the suite is still running")
	}
}

func TestAFailedCheckEndsTheSuites(t *testing.T) {
	var said bytes.Buffer
	output, passes, pid := endedE2E(t, func(*stepControl) {
		endSuitesFor(&said, "Typecheck")
		endSuitesFor(&said, "Lint")
	})
	assertEndedEarly(t, output, passes, pid)
	if err := steps.endedElsewhere(); err != nil {
		t.Errorf("endedElsewhere = %v, but the check failed here", err)
	}
	if said.String() != commitqueue.EndingSuitesPrefix+"Typecheck failed\n" {
		t.Errorf("said %q, want the first failure once", said.String())
	}
}

// The checks run on a worker and fail there; this machine has the suites.
func TestAFailureOnTheWorkerEndsTheSuitesHere(t *testing.T) {
	output, passes, pid := endedE2E(t, func(control *stepControl) {
		data, err := json.Marshal(commitqueue.RunControl{EndSuites: "Typecheck failed"})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(control.path, data, 0o644); err != nil {
			t.Fatal(err)
		}
	})
	assertEndedEarly(t, output, passes, pid)
	// Only this error keeps the part here from reading as passed.
	if err := steps.endedElsewhere(); err == nil || !strings.Contains(err.Error(), "Typecheck failed") {
		t.Errorf("endedElsewhere = %v, want Typecheck failed", err)
	}
}

// A run that skips its checks commits although one failed, so nothing ends.
func TestAFailureEndsNothingWhenAllChecksAreSkipped(t *testing.T) {
	control, _ := useSteps(t)
	askSkipAll(t, control)
	var out bytes.Buffer
	endSuitesFor(&out, "Typecheck")
	if out.Len() != 0 || control.endReason() != "" {
		t.Errorf("ended the suites: %q", out.String())
	}
}

// The setting is off unless it is set: a failed check then ends nothing.
func TestEndOnFailureIsOffByDefault(t *testing.T) {
	stage := newE2ERepo(t)
	run1 := func(setting string) string {
		control, _ := useSteps(t)
		t.Cleanup(func() { reportDir = "" })
		stage(".pre-commit.json", `{"features": {"consoleCheck": true}, "apps": {"web": {"path": "apps/web"}}, "e2eConfig": {`+setting+`}, "reportDir": "reports"}`)
		stage("apps/web/a.ts", "console.log('x');")
		stdout := captureStdout(t)
		if err := run(); err == nil {
			t.Error("the console check did not fail the run")
		}
		_ = control
		return stdout()
	}
	if got := run1(""); strings.Contains(got, commitqueue.EndingSuitesPrefix) {
		t.Errorf("ended the suites without the setting:\n%s", got)
	}
	if got := run1(`"endOnFailure": true`); !strings.Contains(got, commitqueue.EndingSuitesPrefix+"Console check failed\n") {
		t.Errorf("did not end the suites with the setting:\n%s", got)
	}
}
