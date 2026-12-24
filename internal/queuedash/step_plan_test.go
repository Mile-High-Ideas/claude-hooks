package queuedash

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const planTestConfig = `{
  // features as a repo that has just turned oracles on
  "features": { "changelog": true, "tests": true, "oracles": true, "e2e": true, "lint": false },
  "oraclesConfig": { "suites": [{ "name": "backend", "paths": ["packages/backend/", "bun.lockb"] }] },
  "e2eConfig": { "suites": [
    { "name": "portal", "paths": ["apps/portal/"] },
    { "name": "elsewhere", "paths": ["apps/portal/"], "os": ["plan9"] }
  ] }
}`

func planFor(t *testing.T, config string, staged stagedFiles, remote bool) *StepPlan {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".pre-commit.json"), []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
	return ReadStepPlan(dir, staged, remote, nil)
}

func TestReadStepPlan(t *testing.T) {
	staged := func(files ...string) stagedFiles { return stagedFiles{files: files, known: true} }
	tests := []struct {
		name   string
		staged stagedFiles
		remote bool
		want   string
	}{
		{"an affected oracle suite", staged("packages/backend/a.ts"), false, "Changelog|Oracles|Oracles backend|Tests"},
		{"no affected suite", staged("docs/a.md"), false, "Changelog|Tests"},
		{"a suite for another system", staged("apps/portal/a.tsx"), false, "Changelog|Tests|End-to-end tests|End-to-end tests portal"},
		{"a remote run may have that system", staged("apps/portal/a.tsx"), true, "Changelog|Tests|End-to-end tests|End-to-end tests portal|End-to-end tests elsewhere"},
		{"staged files unknown", stagedFiles{}, false, "Changelog|Oracles|Oracles backend|Tests|End-to-end tests|End-to-end tests portal"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := strings.Join(planFor(t, planTestConfig, tt.staged, tt.remote).steps, "|"); got != tt.want {
				t.Errorf("steps = %s\n want  %s", got, tt.want)
			}
		})
	}
	if ReadStepPlan(t.TempDir(), stagedFiles{}, false, nil) != nil {
		t.Error("planned a run without a config")
	}
}

func TestPendingStepsFollowTheRunsConfig(t *testing.T) {
	past := func(name, repo string, steps ...string) Run {
		return stateRun(name, StateFinished, func(r *Run) { r.RepoKey = repo }, func() []stateStep {
			var out []stateStep
			for _, step := range steps {
				out = append(out, stateStep{name: step, result: StepPassed, start: qdI64(1)})
			}
			return out
		}())
	}
	history := []Run{
		past("other", "other-app", "Go tests", "Typecheck"),
		past("before", "acme-app", "Changelog", "Lint", "Lint portal", "Repo's own step", "Tests", "Tests web", "End-to-end tests", "End-to-end tests portal"),
	}
	backend := stagedFiles{files: []string{"packages/backend/a.ts"}, known: true}
	run := stateRun("now", StateRunning, func(r *Run) {
		r.RepoKey = "acme-app"
		r.Plan = planFor(t, planTestConfig, backend, false)
	}, []stateStep{{name: "Changelog", result: StepPassed, start: qdI64(1)}})

	got := PendingSteps(run, history)

	// Lint is off and no e2e suite is affected; Oracles has never run.
	want := []string{"Repo's own step", "Tests", "Tests web", "Oracles", "Oracles backend"}
	if !slices.Equal(got, want) {
		t.Errorf("pending = %q\n   want  %q", got, want)
	}

	view := runningView(run, 10, history, &typicalCache{history: history, byMode: map[TestMode]map[string]*float64{}})
	last := view.Pending[len(view.Pending)-1]
	if last.Name != "Oracles backend" || last.TypicalMs != nil {
		t.Errorf("a check with no history got %+v, want no time estimate", last)
	}

	run.Plan = nil
	if got := PendingSteps(run, history); !slices.Contains(got, "Lint portal") || slices.Contains(got, "Go tests") {
		t.Errorf("without a plan, want this repository's last steps, got %q", got)
	}
}

func TestReadStepPlanSaysWhyASuiteRuns(t *testing.T) {
	config := `{
  "features": { "e2e": true },
  "e2eConfig": { "ignore": ["*.test.*"], "suites": [
    { "name": "portal", "paths": ["apps/portal/"] },
    { "name": "mobile", "paths": ["apps/mobile/", "packages/backend/"], "ignore": [".changelog/"] }
  ] }
}`
	staged := stagedFiles{known: true, files: []string{"apps/portal/a.test.tsx", "apps/mobile/a.ts", "apps/mobile/.changelog/x.txt", "packages/backend/b.ts"}}
	plan := planFor(t, config, staged, false)
	if got := strings.Join(plan.steps, "|"); got != "End-to-end tests|End-to-end tests mobile" {
		t.Errorf("steps = %s, want mobile only", got)
	}
	if got, want := plan.reasonFor("End-to-end tests mobile"), "apps/mobile (1 file), packages/backend (1 file); 1 ignored"; got != want {
		t.Errorf("reason %q, want %q", got, want)
	}
	if got := planFor(t, config, stagedFiles{}, false).reasonFor("End-to-end tests mobile"); got != "" {
		t.Errorf("reason %q for files that could not be read", got)
	}
}

func TestAStepShowsTheReasonItsLogGives(t *testing.T) {
	log := ParseLog("  ℹ End-to-end tests portal does not run: no matching files\n" +
		"  ℹ End-to-end tests mobile runs for: apps/mobile (6 files), packages/backend (9 files); 3 ignored\n" +
		"  ▶ 09:13:22 End-to-end tests mobile\n")
	steps := absoluteSteps(log, func(*string) *int64 { return nil })
	if len(steps) != 1 || steps[0].Reason != "apps/mobile (6 files), packages/backend (9 files); 3 ignored" {
		t.Errorf("steps = %+v", steps)
	}
	if startNewAttempt(&log); log.Reasons != nil {
		t.Error("a requeued run kept its first attempt's reasons")
	}
}

func TestASuiteWithInputsIsPendingUntilItsLogRulesItOut(t *testing.T) {
	config := `{
  "features": { "e2e": true },
  "e2eConfig": { "suites": [
    { "name": "mobile", "label": "iOS", "paths": ["packages/"], "inputs": ["list-inputs"] }
  ] }
}`
	const step = "End-to-end tests mobile"
	run := Run{Plan: planFor(t, config, stagedFiles{known: true, files: []string{"packages/a.ts"}}, false)}
	if got, want := run.Plan.reasonFor(step), "packages (1 file); runs only if it uses what changed"; got != want {
		t.Errorf("reason %q, want %q", got, want)
	}
	if !slices.Contains(PendingSteps(run, nil), step) {
		t.Error("the suite is not pending before the log speaks of it")
	}

	log := ParseLog("  ℹ End-to-end tests mobile is labelled: End-to-end tests iOS\n" +
		"  ℹ End-to-end tests iOS does not run: it uses nothing changed in packages (1 file)\n")
	run.ruledOut = log.RuledOut
	if slices.Contains(PendingSteps(run, nil), step) {
		t.Error("the suite is still pending after the log ruled it out")
	}

	log = ParseLog("  ℹ End-to-end tests mobile does not run: it uses nothing changed in packages (1 file)\n" +
		"  ℹ End-to-end tests mobile runs for: packages (2 files)\n")
	if log.RuledOut[step] {
		t.Error("the last word was that it runs")
	}
}
