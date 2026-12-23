package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/milehighideas/claude-hooks/internal/queuedash"
)

func TestShortDuration(t *testing.T) {
	for d, want := range map[time.Duration]string{
		30 * time.Minute: "30m", 90 * time.Minute: "1h30m", time.Hour: "1h", 45 * time.Second: "45s", 10*time.Minute + 5*time.Second: "10m5s",
	} {
		if got := shortDuration(d); got != want {
			t.Errorf("shortDuration(%v) = %q, want %q", d, got, want)
		}
	}
}

func TestTestProgress(t *testing.T) {
	for _, tt := range []struct{ name, output, want string }{
		{"nothing yet", "building\nerror: a warning about failed things\n", "no test had finished"},
		{"maestro", "[Passed] Sign in (54s)\n[Passed] Every tab (1m 1s)\n", "2 tests passed, none failed"},
		{"maestro with a failure", "[Passed] Sign in (54s)\n[Failed] Every tab (1m 1s) (Element not found)\n", "1 test passed, 1 failed"},
		{"playwright", "  ✓   1 [chromium] › a.spec.ts:3:5 › opens (1.2s)\n  ✘  2 [chromium] › b.spec.ts:3:5 › saves (9s)\n", "1 test passed, 1 failed"},
	} {
		if got := testProgress(tt.output); got != tt.want {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
	}
}

// The reason comes first in the report, before output that says something else.
func TestATimedOutSuitesReportSaysSoFirst(t *testing.T) {
	reportDir = t.TempDir()
	t.Cleanup(func() { reportDir = "" })
	output := strings.Repeat("clang -Werror=return-type a.m\n", 500) + "[Passed] Sign in (54s)\nerror: script \"e2e\" exited with code 143\n"
	err := &errSuiteTimeout{after: 30 * time.Minute, setting: "timeoutSeconds", progress: testProgress(output)}
	writeFailedSuiteReport("e2e", "mobile", "End-to-end: iOS", output, err)

	const reason = "timed out after 30m (limit timeoutSeconds): 1 test passed, none failed"
	for _, name := range []string{"findings.txt", "fullreport.txt"} {
		data, readErr := os.ReadFile(filepath.Join(reportDir, "e2e", "mobile", name))
		if readErr != nil {
			t.Fatal(readErr)
		}
		text := string(data)
		at := strings.Index(text, reason)
		if at < 0 || at > strings.Index(text, "clang") || at > strings.Index(text, "code 143") {
			t.Errorf("%s does not say first why it failed:\n%.600s", name, text)
		}
		if name == "findings.txt" && (strings.Count(text, "\n") > timeoutTail+20 || !strings.Contains(text, "Blocking findings: 1\n")) {
			t.Errorf("the findings are the build's output, %d lines:\n%.400s", strings.Count(text, "\n"), text)
		}
	}
}

func TestAnotherFailureKeepsItsFindings(t *testing.T) {
	reportDir = t.TempDir()
	t.Cleanup(func() { reportDir = "" })
	writeFailedSuiteReport("e2e", "portal", "End-to-end: portal", "ok\n[Failed] Sign in (3s)\n", errors.New("exit status 1"))
	data, err := os.ReadFile(filepath.Join(reportDir, "e2e", "portal", "findings.txt"))
	if err != nil || !strings.Contains(string(data), "exit status 1\n\n[Failed] Sign in (3s)\n") {
		t.Errorf("findings: %v\n%s", err, data)
	}
}

// The dashboard's failure for the run is the reason, not only the suite's name.
func TestTheStatusLineSaysWhyASuiteTimedOut(t *testing.T) {
	err := &errSuiteTimeout{after: 20 * time.Minute, setting: "buildTimeoutSeconds", building: true, progress: "no test had finished"}
	log := queuedash.ParseLog("  ▶ 10:00:00 End-to-end tests mobile\n  ❌ End-to-end tests mobile (10:20:00, 20m0s, " + suiteFailureDetail(err) + ")\n")
	const want = "timed out after 20m building (limit buildTimeoutSeconds): no test had finished"
	if len(log.Steps) != 1 || log.Steps[0].Note == nil || *log.Steps[0].Note != want {
		t.Errorf("steps = %+v, want the note %q", log.Steps, want)
	}
	if got := suiteFailureDetail(errors.New("exit status 1")); got != "" {
		t.Errorf("another failure has the detail %q", got)
	}
}
