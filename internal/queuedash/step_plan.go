package queuedash

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/milehighideas/claude-hooks/internal/checknames"
	"github.com/milehighideas/claude-hooks/internal/jsonc"
)

// StepPlan is what a run's own .pre-commit.json says it will do. The history
// alone cannot say: a check turned on since the last run is not in it.
type StepPlan struct {
	features map[string]bool
	// steps are the enabled checks, in the order they start, and the suites
	// of e2e and oracles that the commit affects.
	steps []string
}

// planConfig is the part of .pre-commit.json a plan reads.
type planConfig struct {
	Features map[string]bool `json:"features"`
	E2E      planSuites      `json:"e2eConfig"`
	Oracles  planSuites      `json:"oraclesConfig"`
}

type planSuites struct {
	Suites []planSuite `json:"suites"`
}

type planSuite struct {
	Name  string   `json:"name"`
	Paths []string `json:"paths"`
	OS    []string `json:"os"`
}

// ReadStepPlan plans a run in worktree that commits staged. remote runs may
// put a suite on another system, so its os is not judged. Without a readable
// config there is no plan.
func ReadStepPlan(worktree string, staged stagedFiles, remote bool) *StepPlan {
	var config planConfig
	if err := jsonc.Unmarshal(filepath.Join(worktree, ".pre-commit.json"), &config); err != nil {
		return nil
	}
	plan := &StepPlan{features: config.Features}
	suites := map[string][]planSuite{"e2e": config.E2E.Suites, "oracles": config.Oracles.Suites}
	for _, check := range checknames.All {
		if !config.Features[check.Key] {
			continue
		}
		all, hasSuites := suites[check.Key]
		if !hasSuites {
			plan.steps = append(plan.steps, check.Name)
			continue
		}
		var names []string
		for _, suite := range all {
			runsHere := remote || len(suite.OS) == 0 || slices.Contains(suite.OS, runtime.GOOS)
			if runsHere && staged.affects(suite.Paths) {
				names = append(names, check.Name+" "+suite.Name)
			}
		}
		if len(names) > 0 {
			plan.steps = append(append(plan.steps, check.Name), names...)
		}
	}
	return plan
}

// rulesOut reports whether the plan says step will not run: its check is off,
// or it is a suite check (or one of its suites) the commit does not affect.
// A step that belongs to no known check is never ruled out. Neither is Tests,
// which one app's override can turn on with the feature off.
func (p *StepPlan) rulesOut(step string) bool {
	check, ok := checkOf(step)
	if !ok || check.Key == "tests" {
		return false
	}
	if check.Key == "e2e" || check.Key == "oracles" {
		return !slices.Contains(p.steps, step)
	}
	return !p.features[check.Key]
}

// checkOf finds the check that step is, or is a part of ("Lint portal").
func checkOf(step string) (checknames.Check, bool) {
	for _, check := range checknames.All {
		if step == check.Name || strings.HasPrefix(step, check.Name+" ") {
			return check, true
		}
	}
	return checknames.Check{}, false
}

// stagedFiles is one look at what a run is committing. known is false when
// that look failed; every suite then counts as affected.
type stagedFiles struct {
	files []string
	known bool
}

func (s stagedFiles) affects(paths []string) bool {
	return !s.known || slices.ContainsFunc(s.files, func(file string) bool {
		return checknames.PathsMatch(paths, file)
	})
}

// readStagedFiles lists what a commit in worktree has staged, as pre-commit
// lists it. It takes no lock, so it cannot get in the commit's way.
func readStagedFiles(worktree string) (stagedFiles, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "git", "--no-optional-locks", "-C", worktree,
		"diff", "--cached", "--name-only", "--diff-filter=ACMR").Output()
	if err != nil {
		return stagedFiles{}, fmt.Errorf("list staged files in %s: %w", worktree, err)
	}
	files := strings.FieldsFunc(string(out), func(r rune) bool { return r == '\n' })
	return stagedFiles{files: files, known: true}, nil
}
