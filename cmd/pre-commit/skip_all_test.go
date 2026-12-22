package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/milehighideas/claude-hooks/internal/commitqueue"
)

func askSkipAll(t *testing.T, control *stepControl) {
	t.Helper()
	data, err := json.Marshal(commitqueue.RunControl{SkipChecks: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(control.path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSkipAllKeepsEveryLaterStepFromStarting(t *testing.T) {
	control, _ := useSteps(t)
	var out bytes.Buffer
	if !beginStep(&out, "Lint") {
		t.Fatal("a step was skipped before anyone asked")
	}
	askSkipAll(t, control)
	for _, step := range []string{"Typecheck", "Tests web", "End-to-end tests portal"} {
		if beginStep(&out, step) {
			t.Errorf("%s started", step)
		}
	}
	if err := control.settle(&out, nil); err != nil {
		t.Errorf("settle = %v", err)
	}
	if !strings.Contains(out.String(), "all remaining checks skipped on request") {
		t.Errorf("the run is not marked:\n%s", out.String())
	}
}

func TestSkipAllForgivesAnEarlierFailure(t *testing.T) {
	control, _ := useSteps(t)
	failure := errors.New("1 check(s) failed")
	var out bytes.Buffer
	if err := control.settle(&out, failure); !errors.Is(err, failure) || out.Len() != 0 {
		t.Errorf("without a request: %v %q, want the failure", err, out.String())
	}
	askSkipAll(t, control)
	if err := control.settle(&out, failure); err != nil {
		t.Errorf("with a request: %v, want the commit to go on", err)
	}
	if !strings.Contains(out.String(), "although: 1 check(s) failed") {
		t.Errorf("the failure is not mentioned:\n%s", out.String())
	}
}

func TestSkipAllAfterTheLastCheckMarksNothing(t *testing.T) {
	control, _ := useSteps(t)
	askSkipAll(t, control)
	var out bytes.Buffer
	if err := control.settle(&out, nil); err != nil || out.Len() != 0 {
		t.Errorf("settle = %v %q; every check ran, so none was skipped", err, out.String())
	}
}
