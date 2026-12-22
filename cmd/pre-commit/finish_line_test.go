package main

import (
	"bytes"
	"errors"
	"testing"

	"github.com/milehighideas/claude-hooks/internal/convexrules"
	"github.com/milehighideas/claude-hooks/internal/queuedash"
)

// The dashboard learns that a step ended only from the line printed here, so
// what one side prints the other has to read.
func TestTheDashboardReadsEveryFinishLine(t *testing.T) {
	useReportDir(t)
	details := []string{
		"", "skipped", "no go files", "3 apps", "62 file(s)", "3 violation(s)",
		"2 target(s) failed", "mobile 1 file(s), portal 2 file(s)", "1 package(s)",
		"after 1 retry", convexrules.LegacyEslintKeyWarning,
		"open a (b): no such file\nsecond line (c)",
	}
	prints := map[string]func(w *bytes.Buffer, detail string){
		"passed":  func(w *bytes.Buffer, detail string) { printStatusTo(w, "Convex check", true, detail) },
		"failed":  func(w *bytes.Buffer, detail string) { printStatusTo(w, "Convex check", false, detail) },
		"warning": func(w *bytes.Buffer, detail string) { printWarningStatusTo(w, "Convex check", detail) },
	}
	for result, print := range prints {
		for _, detail := range details {
			var out bytes.Buffer
			beginStep(&out, "Convex check")
			print(&out, detail)
			steps := queuedash.ParseLog(out.String()).Steps
			if len(steps) != 1 {
				t.Errorf("%s with %q: %d steps, want 1", result, detail, len(steps))
				continue
			}
			want := queuedash.StepResult(result)
			if detail == "skipped" && result == "passed" {
				want = queuedash.StepSkipped
			}
			if steps[0].Result != want || steps[0].DurationMs == nil {
				t.Errorf("%s with %q: read as %s, duration %v", result, detail, steps[0].Result, steps[0].DurationMs)
			}
		}
	}
}

func TestRunStepAlwaysPrintsAFinishLine(t *testing.T) {
	useReportDir(t)
	failure := errors.New("tiers command failed")
	for _, tc := range []struct {
		err  error
		want queuedash.StepResult
	}{{nil, queuedash.StepPassed}, {failure, queuedash.StepFailed}} {
		var out bytes.Buffer
		if err := runStep(&out, "Tiers gen", func() error { return tc.err }); !errors.Is(err, tc.err) {
			t.Errorf("runStep = %v, want %v", err, tc.err)
		}
		steps := queuedash.ParseLog(out.String()).Steps
		if len(steps) != 1 || steps[0].Result != tc.want {
			t.Errorf("steps = %+v, want one %s", steps, tc.want)
		}
	}
}
