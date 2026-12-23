package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/milehighideas/claude-hooks/internal/queuedash"
)

func labelledSuites(t *testing.T) []E2ESuite {
	t.Helper()
	suites := []E2ESuite{{Name: "portal"}, {Name: "mobile", Label: "iOS"}, {Name: "mobile-android", Label: "Android"}}
	previous := stepLabels
	registerSuiteLabels(suites)
	t.Cleanup(func() { stepLabels = previous })
	return suites
}

// What is printed with a label, the dashboard reads back as the suite's name.
func TestSuiteLabelsArePrintedAndReadBack(t *testing.T) {
	reportDir = t.TempDir()
	t.Cleanup(func() { reportDir = "" })
	suites := labelledSuites(t)
	var out bytes.Buffer
	printSuiteLabels(&out, suites)
	for _, suite := range suites {
		beginStep(&out, e2eStepName(suite))
		printStatusTo(&out, e2eStepName(suite), true, "")
	}
	if strings.Contains(out.String(), "✅ End-to-end tests mobile") || !strings.Contains(out.String(), "✅ End-to-end tests iOS (") {
		t.Errorf("printed without the labels:\n%s", out.String())
	}
	var names []string
	for _, step := range queuedash.ParseLog(out.String()).Steps {
		if step.Result != queuedash.StepPassed {
			t.Errorf("%s = %s", step.Name, step.Result)
		}
		names = append(names, step.Name)
	}
	if got := strings.Join(names, ", "); got != "End-to-end tests portal, End-to-end tests mobile, End-to-end tests mobile-android" {
		t.Errorf("read back as %s", got)
	}
}

func TestValidateSuiteLabels(t *testing.T) {
	for _, tt := range []struct {
		name    string
		suites  []E2ESuite
		wantErr string
	}{
		{"none", []E2ESuite{{Name: "a"}, {Name: "b"}}, ""},
		{"different", []E2ESuite{{Name: "a", Label: "A"}, {Name: "b", Label: "B two"}}, ""},
		{"its own name", []E2ESuite{{Name: "a", Label: "a"}}, ""},
		{"twice", []E2ESuite{{Name: "a", Label: "A"}, {Name: "b", Label: "A"}}, "already stands"},
		{"another suite's name", []E2ESuite{{Name: "a", Label: "b"}, {Name: "b"}}, "already stands"},
		{"brackets", []E2ESuite{{Name: "a", Label: "A (new)"}}, "without brackets"},
		{"two lines", []E2ESuite{{Name: "a", Label: "A\nB"}}, "one line"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := validateSuiteLabels(tt.suites)
			if (tt.wantErr == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), tt.wantErr)) {
				t.Errorf("err = %v, want %q", err, tt.wantErr)
			}
		})
	}
}
