package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/milehighideas/claude-hooks/internal/queuedash"
)

// What a step prints also goes to the run's steps file, for a hook that holds
// the output back.
func TestStepLinesGoToTheStepsFile(t *testing.T) {
	reportDir = t.TempDir()
	t.Cleanup(func() { reportDir = "" })
	path := filepath.Join(t.TempDir(), "run.steps")
	t.Setenv(StepsFileEnv, path)
	var out bytes.Buffer

	printStartTo(&out, "End-to-end tests mobile")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := queuedash.ParseLog(string(data)).Steps; len(got) != 1 || got[0].Result != queuedash.StepRunning {
		t.Errorf("after the start: %+v, want it running", got)
	}

	printStatusTo(&out, "End-to-end tests mobile", true, "")
	printStartTo(&out, "Lint")
	printWarningStatusTo(&out, "Lint", "2 file(s)")
	printSkippedOnRequest(&out, "Tests web")
	if data, err = os.ReadFile(path); err != nil {
		t.Fatal(err)
	}
	if string(data) != out.String() {
		t.Errorf("the file has\n%s\nwant what was printed:\n%s", data, out.String())
	}
}

func TestStepLinesWithoutAStepsFile(t *testing.T) {
	t.Setenv(StepsFileEnv, "")
	var out bytes.Buffer
	stepLine(&out, "  ▶ %s\n", "Lint")
	t.Setenv(StepsFileEnv, filepath.Join(t.TempDir(), "gone", "run.steps"))
	stepLine(&out, "  ▶ %s\n", "Tests")
	if out.String() != "  ▶ Lint\n  ▶ Tests\n" {
		t.Errorf("printed %q", out.String())
	}
}
