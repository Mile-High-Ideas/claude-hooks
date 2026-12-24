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
	// reasons says why the commit affects each of those suites, by step.
	reasons map[string]string
	// labels is what to show for the e2e suites that have a label, by step.
	labels map[string]string
	// onDemand names the e2e suites that run only when asked for, in config
	// order.
	onDemand []string
}

// planConfig is the part of .pre-commit.json a plan reads.
type planConfig struct {
	Features map[string]bool `json:"features"`
	E2E      planSuites      `json:"e2eConfig"`
	Oracles  planSuites      `json:"oraclesConfig"`
}

type planSuites struct {
	Suites []planSuite `json:"suites"`
	Ignore []string    `json:"ignore"`
}

type planSuite struct {
	Name   string   `json:"name"`
	Label  string   `json:"label"`
	Group  string   `json:"group"`
	Paths  []string `json:"paths"`
	Ignore []string `json:"ignore"`
	Inputs []string `json:"inputs"`
	OS     []string `json:"os"`
	// OnDemand is e2eConfig.suites[].onDemand.
	OnDemand bool `json:"onDemand"`
}

func readPlanConfig(worktree string) (planConfig, error) {
	var config planConfig
	err := jsonc.Unmarshal(filepath.Join(worktree, ".pre-commit.json"), &config)
	return config, err
}

// ReadStepPlan plans a run in worktree that commits staged. remote runs may
// put a suite on another system, so its os is not judged. asked names the e2e
// suites someone asked for. Without a readable config there is no plan.
func ReadStepPlan(worktree string, staged stagedFiles, remote bool, asked []string) *StepPlan {
	config, err := readPlanConfig(worktree)
	if err != nil {
		return nil
	}
	plan := &StepPlan{features: config.Features, reasons: map[string]string{}, labels: map[string]string{}}
	suites := map[string]planSuites{"e2e": config.E2E, "oracles": config.Oracles}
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
		for _, suite := range all.Suites {
			runsHere := remote || len(suite.OS) == 0 || slices.Contains(suite.OS, runtime.GOOS)
			files := checknames.SuiteFiles{Paths: suite.Paths, Ignore: slices.Concat(all.Ignore, suite.Ignore)}
			reason := files.Reason(staged.files)
			isAsked := check.Key == "e2e" && slices.Contains(asked, suite.Name)
			onDemand := check.Key == "e2e" && suite.OnDemand
			if runsHere && onDemand {
				plan.onDemand = append(plan.onDemand, suite.Name)
			}
			if !runsHere || (!isAsked && (onDemand || (staged.known && !reason.Runs()))) {
				continue
			}
			name := check.Name + " " + suite.Name
			names = append(names, name)
			if check.Key == "e2e" && suite.Label != "" {
				plan.labels[name] = check.Name + " " + suite.Label
			}
			if isAsked {
				plan.reasons[name] = askedReason
			} else if staged.known {
				plan.reasons[name] = reason.String()
				if len(suite.Inputs) > 0 {
					plan.reasons[name] += "; runs only if it uses what changed"
				}
			}
		}
		if len(names) > 0 {
			plan.steps = append(append(plan.steps, check.Name), names...)
		}
	}
	return plan
}

// reasonFor is why step will run, or "" when the plan does not know.
func (p *StepPlan) reasonFor(step string) string {
	if p == nil {
		return ""
	}
	return p.reasons[step]
}

// labelFor is what to show for a step the run has not reached: its config's
// label, or none.
func (r Run) labelFor(step string) string {
	if r.Plan == nil {
		return ""
	}
	return r.Plan.labels[step]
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
