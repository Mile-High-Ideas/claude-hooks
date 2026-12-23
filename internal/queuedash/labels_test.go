package queuedash

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The log calls a suite by its label; everything kept about it goes by its name.
func TestALabelledSuiteKeepsItsName(t *testing.T) {
	in := runInput(t)
	in.Text = strings.Join([]string{
		"[run-commit] queued at 1791992400 pid 4242 on feat/x in /work/app",
		"[commit-slot] issue-1019 holds slot-1 from 15:42:17",
		"  ℹ End-to-end tests mobile-android is labelled: End-to-end tests Android",
		"  ℹ End-to-end tests Android runs for: apps/mobile (2 files)",
		"  ▶ 15:42:20 End-to-end tests Android",
		"  ▶ 15:42:20 End-to-end tests portal",
		"  ❌ End-to-end tests Android (15:43:20, 1m0s)",
		"   ⏩ End-to-end tests Android skipped on request (commit-queue skip)",
		"",
	}, "\n")
	in.StepsText = "  ℹ End-to-end tests mobile is labelled: End-to-end tests iOS\n  ▶ 15:42:18 End-to-end tests iOS\n"

	run := BuildRun(in)
	android := findRunStep(t, run, "End-to-end tests mobile-android")
	if android.Label != "End-to-end tests Android" || android.Result != StepFailed || android.Reason != "apps/mobile (2 files)" {
		t.Errorf("android = %+v", android)
	}
	if ios := findRunStep(t, run, "End-to-end tests mobile"); ios.Label != "End-to-end tests iOS" || ios.Result != StepRunning {
		t.Errorf("ios = %+v, want it from the steps file by its name", ios)
	}
	if portal := findRunStep(t, run, "End-to-end tests portal"); portal.Label != "" {
		t.Errorf("portal has the label %q", portal.Label)
	}
	if len(run.SkippedOnRequest) != 1 || run.SkippedOnRequest[0] != "End-to-end tests mobile-android" {
		t.Errorf("SkippedOnRequest = %v, want the name", run.SkippedOnRequest)
	}

	in.Exit = &ExitInfo{Code: 1, MtimeMs: utc(t, "2026-10-14T15:44:00")}
	assertStr(t, "Failure", BuildRun(in).Failure, "End-to-end tests Android")
}

// Times from before a suite had a label and from after it are one statistic.
func TestALabelDoesNotSplitTheStatistics(t *testing.T) {
	step := func(label string, ms int64) Run {
		return Run{Steps: []RunStep{{Name: "End-to-end tests mobile", Label: label, Result: StepPassed, DurationMs: qdI64(ms)}}}
	}
	stats := StepStats([]Run{step("End-to-end tests iOS", 100), step("", 300)})
	if len(stats) != 1 || stats[0].Count != 2 || stats[0].Label != "End-to-end tests iOS" {
		t.Errorf("stats = %+v, want one with both times and the label", stats)
	}
}

func TestAPendingSuiteShowsItsLabel(t *testing.T) {
	worktree := t.TempDir()
	config := `{"features": {"e2e": true}, "e2eConfig": {"suites": [{"name": "mobile", "label": "iOS", "paths": ["apps/mobile"]}]}}`
	if err := os.WriteFile(filepath.Join(worktree, ".pre-commit.json"), []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
	run := stateRun("now", StateRunning, func(r *Run) {
		r.Plan = ReadStepPlan(worktree, stagedFiles{files: []string{"apps/mobile/a.ts"}, known: true}, true)
	}, nil)
	view := runningView(run, stateNowMs, nil, &typicalCache{byMode: map[TestMode]map[string]*float64{}})
	for _, pending := range view.Pending {
		if pending.Name == "End-to-end tests mobile" && pending.Label == "End-to-end tests iOS" {
			return
		}
	}
	t.Errorf("Pending = %+v, want the suite with its label", view.Pending)
}

// Text is cut off by the "cut" class alone, which shows it whole on hover and on
// focus. A rule of its own elsewhere would hide text for good.
func TestThePageCutsTextInOnePlace(t *testing.T) {
	page, err := os.ReadFile("dashboard.html")
	if err != nil {
		t.Fatal(err)
	}
	rules := regexp.MustCompile(`(?s)([^{}]+)\{([^{}]*text-overflow[^{}]*|[^{}]*line-clamp[^{}]*)\}`).FindAllStringSubmatch(string(page), -1)
	if len(rules) != 1 || !strings.HasSuffix(strings.TrimSpace(rules[0][1]), ".cut") {
		for _, rule := range rules {
			t.Errorf("cuts text: %s", strings.TrimSpace(rule[1]))
		}
	}
}
