package queuedash

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var (
	portalSuite  = E2ESuite{Step: "End-to-end tests portal", Name: "portal"}
	iosSuite     = E2ESuite{Step: "End-to-end tests mobile", Name: "iOS", Group: "mobile"}
	androidSuite = E2ESuite{Step: "End-to-end tests mobile-android", Name: "Android", Group: "mobile"}
)

func TestTheSkippedPillNamesWhatIsSkipped(t *testing.T) {
	all := []E2ESuite{portalSuite, iosSuite, androidSuite}
	passed := func(suite E2ESuite) []RunStep { return []RunStep{{Name: suite.Step, Result: StepPassed}} }
	const every = "End-to-end tests"
	for _, tc := range []struct {
		name  string
		run   Run
		text  string
		names string
	}{
		{"nothing asked", Run{E2ESuites: all}, "", ""},
		{"only Android", Run{E2ESuites: all, SkipRequested: []string{androidSuite.Step}}, "Android e2e skipped", "Android"},
		{"only iOS", Run{E2ESuites: all, SkipRequested: []string{iosSuite.Step}}, "iOS e2e skipped", "iOS"},
		{"both mobile suites", Run{E2ESuites: all, SkipRequested: []string{iosSuite.Step, androidSuite.Step}}, "mobile e2e skipped", "iOS, Android"},
		{"one of them already skipped", Run{E2ESuites: all, SkipRequested: []string{iosSuite.Step}, SkippedOnRequest: []string{androidSuite.Step}}, "mobile e2e skipped", "iOS, Android"},
		{"portal and Android", Run{E2ESuites: all, SkipRequested: []string{portalSuite.Step, androidSuite.Step}}, "portal and Android e2e skipped", "portal, Android"},
		{"every suite, one by one", Run{E2ESuites: all, SkipRequested: []string{portalSuite.Step, iosSuite.Step, androidSuite.Step}}, "e2e skipped", "portal, iOS, Android"},
		{"all e2e", Run{E2ESuites: all, SkipRequested: []string{every}}, "e2e skipped", "portal, iOS, Android"},
		{"iOS does not apply", Run{E2ESuites: []E2ESuite{portalSuite, androidSuite}, SkipRequested: []string{androidSuite.Step}}, "Android e2e skipped", "Android"},
		{"both apply, no portal", Run{E2ESuites: []E2ESuite{iosSuite, androidSuite}, SkipRequested: []string{iosSuite.Step, androidSuite.Step}}, "e2e skipped", "iOS, Android"},
		{"iOS had passed when all e2e was skipped", Run{E2ESuites: all, SkipRequested: []string{every}, Steps: passed(iosSuite)}, "portal and Android e2e skipped", "portal, Android"},
		{"iOS had passed when it was skipped", Run{E2ESuites: all, SkipRequested: []string{iosSuite.Step, androidSuite.Step}, Steps: passed(iosSuite)}, "Android e2e skipped", "Android"},
		{"no suites known", Run{SkippedOnRequest: []string{every}}, "e2e skipped", ""},
	} {
		text, names := "", ""
		if skip := tc.run.skipOf(); skip != nil {
			text, names = skip.Text, strings.Join(skip.Suites, ", ")
		}
		if text != tc.text || names != tc.names {
			t.Errorf("%s: %q (%s), want %q (%s)", tc.name, text, names, tc.text, tc.names)
		}
	}
}

func TestTheGroupButtonIsThereWhileASuiteIsLeft(t *testing.T) {
	all := []E2ESuite{portalSuite, iosSuite, androidSuite}
	both := []string{iosSuite.Step, androidSuite.Step}
	over := []RunStep{{Name: iosSuite.Step, Result: StepPassed}, {Name: androidSuite.Step, Result: StepFailed}}
	for _, tc := range []struct {
		name string
		run  Run
		want string
	}{
		{"both left", Run{State: StateRunning, E2ESuites: all}, "skip mobile: iOS, Android"},
		{"one running", Run{State: StateRunning, E2ESuites: all, Steps: []RunStep{{Name: iosSuite.Step, Result: StepRunning}}}, "skip mobile: iOS, Android"},
		{"iOS passed", Run{State: StateRunning, E2ESuites: all, Steps: over[:1]}, "skip mobile: Android"},
		{"iOS skipped", Run{State: StateRunning, E2ESuites: all, SkipRequested: both[:1]}, "skip mobile: Android"},
		{"both skipped, running", Run{State: StateRunning, E2ESuites: all, SkipRequested: both}, ""},
		{"both skipped, waiting", Run{State: StateWaiting, E2ESuites: all, SkipRequested: both}, "run mobile: iOS, Android"},
		{"both over", Run{State: StateRunning, E2ESuites: all, Steps: over}, ""},
		{"all e2e skipped", Run{State: StateWaiting, E2ESuites: all, SkipRequested: []string{"End-to-end tests"}}, ""},
		{"all checks skipped", Run{State: StateRunning, E2ESuites: all, SkipChecksAsked: true}, ""},
		{"no mobile suite applies", Run{State: StateRunning, E2ESuites: []E2ESuite{portalSuite}}, ""},
	} {
		var got []string
		for _, action := range tc.run.groupActions() {
			verb := "skip"
			if action.Undo {
				verb = "run"
			}
			got = append(got, verb+" "+action.Group+": "+strings.Join(action.Names, ", "))
		}
		if strings.Join(got, "; ") != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

// A branch from before the suites had labels and a group gets them from the
// repository's default branch.
func TestSuiteNamesComeFromTheDefaultBranchWhenABranchHasNone(t *testing.T) {
	repo := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", repo, "-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	config := func(ios, android string) {
		t.Helper()
		text := `{ "features": { "e2e": true }, "e2eConfig": { "suites": [
  { "name": "mobile", ` + ios + ` "paths": ["apps/"] },
  { "name": "mobile-android", ` + android + ` "paths": ["apps/"] } // both
] } }`
		if err := os.WriteFile(filepath.Join(repo, ".pre-commit.json"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q")
	config(`"label": "iOS", "group": "mobile",`, `"label": "Android", "group": "mobile",`)
	git("add", ".pre-commit.json")
	git("commit", "-qm", "feat: name the suites")
	git("update-ref", "refs/remotes/origin/main", "HEAD")
	config("", `"label": "Pixel",`)

	c := NewCollector(nil, nil, nil)
	got := c.suiteInfoFor("acme", repo, time.Now())
	if ios := got[iosSuite.Step]; ios != iosSuite {
		t.Errorf("iOS = %+v, want %+v", ios, iosSuite)
	}
	if android := got[androidSuite.Step]; android.Name != "Pixel" || android.Group != "mobile" {
		t.Errorf("Android = %+v, want the branch's own label and the default branch's group", android)
	}

	// A run whose worktree is gone does not make the others forget.
	c = NewCollector(nil, nil, nil)
	c.suiteInfoFor("acme", filepath.Join(repo, "gone"), time.Now())
	if ios := c.suiteInfoFor("acme", repo, time.Now())[iosSuite.Step]; ios != iosSuite {
		t.Errorf("after a removed worktree: iOS = %+v, want %+v", ios, iosSuite)
	}
}

func TestTheSuitesOfARunComeFromItsPlanAndItsLog(t *testing.T) {
	names := suiteInfo{iosSuite.Step: iosSuite, androidSuite.Step: androidSuite}
	run := Run{
		Steps:            []RunStep{{Name: "Tests"}, {Name: "End-to-end tests"}, {Name: portalSuite.Step}},
		suitesInLog:      []string{iosSuite.Step, portalSuite.Step, "Oracles backend"},
		SkippedOnRequest: []string{androidSuite.Step},
	}
	var got []string
	for _, suite := range e2eSuitesOf(run, names) {
		got = append(got, suite.Name)
	}
	if want := "portal, iOS, Android"; strings.Join(got, ", ") != want {
		t.Errorf("suites = %q, want %s", got, want)
	}
}

// A suite that uses nothing of what changed is left out once its run says so: it
// is no part of what is skipped, and there is nothing of it to skip.
func TestASuiteTheLogRulesOutDoesNotApply(t *testing.T) {
	names := suiteInfo{portalSuite.Step: portalSuite, iosSuite.Step: iosSuite, androidSuite.Step: androidSuite}
	plan := &StepPlan{steps: []string{"End-to-end tests", portalSuite.Step, iosSuite.Step, androidSuite.Step}}
	const ruledOut = "  ℹ End-to-end tests mobile is labelled: End-to-end tests iOS\n" +
		"  ℹ End-to-end tests iOS does not run: it uses nothing changed in packages (1 file)\n"
	for _, tc := range []struct {
		name, log   string
		asked       []string
		text, group string
	}{
		{"both apply", "", []string{iosSuite.Step, androidSuite.Step}, "mobile e2e skipped", ""},
		{"iOS left out, Android skipped", ruledOut, []string{androidSuite.Step}, "Android e2e skipped", ""},
		{"iOS left out, the group skipped before", ruledOut, []string{iosSuite.Step, androidSuite.Step}, "Android e2e skipped", ""},
		{"iOS left out, nothing skipped", ruledOut, nil, "", "Android"},
		{"iOS left out, only that asked", ruledOut, []string{iosSuite.Step}, "", "Android"},
		{"iOS left out, all e2e skipped", ruledOut, []string{"End-to-end tests"}, "e2e skipped", ""},
	} {
		run := Run{State: StateRunning, Plan: plan, SkipRequested: tc.asked, ruledOut: ParseLog(tc.log).RuledOut}
		run.E2ESuites = e2eSuitesOf(run, names)
		text, group := "", ""
		if skip := run.skipOf(); skip != nil {
			text = skip.Text
		}
		for _, action := range run.groupActions() {
			group += strings.Join(action.Names, ", ")
		}
		if text != tc.text || group != tc.group {
			t.Errorf("%s: %q with a button for %q, want %q and %q", tc.name, text, group, tc.text, tc.group)
		}
	}
}

func TestThePageShowsThePillAndTheGroupButtons(t *testing.T) {
	page, err := os.ReadFile("dashboard.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"run.e2eSkip", "suiteGroupButtons(run, false)", "suiteGroupButtons(w, true)", "button.skip-group", "includes(E2E_STEP)"} {
		if !strings.Contains(string(page), want) {
			t.Errorf("dashboard.html has no %q", want)
		}
	}
}
