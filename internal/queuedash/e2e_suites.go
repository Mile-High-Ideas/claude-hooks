package queuedash

import (
	"slices"
	"strings"

	"github.com/milehighideas/claude-hooks/internal/commitqueue"
)

// E2ESuite is an e2e suite that applies to a run: its config says the commit
// affects it, or the run's log has it.
type E2ESuite struct {
	// Step is the suite's step name, as a skip names it.
	Step string `json:"step"`
	// Name is what to call the suite: its label, else its name.
	Name string `json:"name"`
	// Group is the group its config puts it in, such as "mobile"; empty for none.
	Group string `json:"group,omitempty"`
}

// E2ESkip says which e2e suites of a run are skipped, or asked to be.
type E2ESkip struct {
	// Text is "Android e2e skipped", "mobile e2e skipped" for a whole group, or
	// "e2e skipped" for every suite that applies.
	Text string `json:"text"`
	// Suites are the names of the skipped suites; empty when the run does not
	// say which it has.
	Suites []string `json:"suites,omitempty"`
}

// SuiteGroupAction is a group whose suites the page offers to skip at once, or
// with Undo to run after all.
type SuiteGroupAction struct {
	Group string `json:"group"`
	// Steps are the suites it is about; Names is what to call them.
	Steps []string `json:"steps"`
	Names []string `json:"names"`
	Undo  bool     `json:"undo,omitempty"`
}

const e2ePrefix = commitqueue.EndToEndStep + " "

// e2eSuitesOf lists the e2e suites that apply to run, in the order its plan and
// its log have them, without the ones its log says do not run. suites is what the
// repository's config calls them.
func e2eSuitesOf(run Run, suites suiteInfo) []E2ESuite {
	var steps []string
	add := func(step string) {
		if strings.HasPrefix(step, e2ePrefix) && !run.ruledOut[step] && !slices.Contains(steps, step) {
			steps = append(steps, step)
		}
	}
	if run.Plan != nil {
		for _, step := range run.Plan.steps {
			add(step)
		}
	}
	for _, step := range run.Steps {
		add(step.Name)
	}
	for _, step := range slices.Concat(run.suitesInLog, run.SkippedOnRequest) {
		add(step)
	}
	out := make([]E2ESuite, 0, len(steps))
	for _, step := range steps {
		out = append(out, suites.suite(step))
	}
	return out
}

// skipOf says which of run's e2e suites are skipped or asked to be, or nil for
// none. One that already finished keeps its result, whatever was asked after.
func (r Run) skipOf() *E2ESkip {
	all := r.skipsEvery()
	if len(r.E2ESuites) == 0 {
		if all {
			return &E2ESkip{Text: "e2e skipped"}
		}
		return nil
	}
	var skipped []E2ESuite
	for _, suite := range r.E2ESuites {
		if r.skipsSuite(suite) {
			skipped = append(skipped, suite)
		}
	}
	if len(skipped) == 0 {
		return nil
	}
	skip := &E2ESkip{Text: "e2e skipped"}
	for _, suite := range skipped {
		skip.Suites = append(skip.Suites, suite.Name)
	}
	if len(skipped) < len(r.E2ESuites) {
		skip.Text = joinNames(groupNames(r.E2ESuites, skipped)) + " e2e skipped"
	}
	return skip
}

// skipsEvery reports whether someone asked to skip all e2e, not one suite.
func (r Run) skipsEvery() bool {
	return slices.Contains(r.SkipRequested, commitqueue.EndToEndStep) ||
		slices.Contains(r.SkippedOnRequest, commitqueue.EndToEndStep)
}

// skipsSuite reports whether suite is skipped, or asked to be and not over.
func (r Run) skipsSuite(suite E2ESuite) bool {
	asked := r.skipsEvery() || slices.Contains(r.SkipRequested, suite.Step) ||
		slices.Contains(r.SkippedOnRequest, suite.Step)
	return asked && !r.suiteOver(suite)
}

// suiteOver reports whether suite ran to its end.
func (r Run) suiteOver(suite E2ESuite) bool {
	return slices.ContainsFunc(r.Steps, func(s RunStep) bool {
		return s.Name == suite.Step &&
			(s.Result == StepPassed || s.Result == StepFailed || s.Result == StepWarning)
	})
}

// groupNames names skipped, with a group's own name where all its suites that
// apply, and more than one, are among them.
func groupNames(applying, skipped []E2ESuite) []string {
	var names []string
	for _, suite := range skipped {
		name := suite.Name
		if suite.Group != "" {
			inGroup := func(s E2ESuite) bool { return s.Group == suite.Group }
			if n := count(applying, inGroup); n > 1 && n == count(skipped, inGroup) {
				name = suite.Group
			}
		}
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names
}

func count(suites []E2ESuite, match func(E2ESuite) bool) int {
	n := 0
	for _, suite := range suites {
		if match(suite) {
			n++
		}
	}
	return n
}

// joinNames is "a", "a and b" or "a, b and c".
func joinNames(names []string) string {
	last := len(names) - 1
	if last < 1 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:last], ", ") + " and " + names[last]
}

// groupActions are the groups with a suite left to skip. A run that waits also
// gets the way back for a group that was asked to be skipped.
func (r Run) groupActions() []SuiteGroupAction {
	var actions []SuiteGroupAction
	if r.SkipChecksAsked || r.skipsEvery() {
		return nil
	}
	for _, group := range suiteGroups(r.E2ESuites) {
		left := SuiteGroupAction{Group: group}
		asked := SuiteGroupAction{Group: group, Undo: true}
		for _, suite := range r.E2ESuites {
			if suite.Group != group || r.suiteOver(suite) || r.takesBack(suite) {
				continue
			}
			action := &left
			if r.skipsSuite(suite) {
				action = &asked
			}
			action.Steps = append(action.Steps, suite.Step)
			action.Names = append(action.Names, suite.Name)
		}
		switch {
		case len(left.Steps) > 0:
			actions = append(actions, left)
		case len(asked.Steps) > 0 && r.State == StateWaiting:
			actions = append(actions, asked)
		}
	}
	return actions
}

// takesBack reports whether suite runs only because someone asked for it, on a
// run still waiting: the page then offers to take that back, not to skip it.
func (r Run) takesBack(suite E2ESuite) bool {
	return r.State == StateWaiting && slices.ContainsFunc(r.OnDemand, func(s OnDemandSuite) bool {
		return s.Step == suite.Step && s.State == OnDemandAsked
	})
}

// suiteGroups are the groups of suites, each once, in order.
func suiteGroups(suites []E2ESuite) []string {
	var groups []string
	for _, suite := range suites {
		if suite.Group != "" && !slices.Contains(groups, suite.Group) {
			groups = append(groups, suite.Group)
		}
	}
	return groups
}
