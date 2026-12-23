// Package checknames names each pre-commit check as its step lines do, so
// pre-commit, which prints them, and the queue dashboard, which lists the
// checks a run has still to do, agree.
package checknames

import "strings"

// Names of the checks made of suites, each with a step of its own.
const (
	EndToEnd = "End-to-end tests"
	Oracles  = "Oracles"
)

// Check is a check's features key in .pre-commit.json and its step name.
type Check struct {
	Key  string
	Name string
}

// All lists the checks that print a step, in the order pre-commit starts them.
var All = []Check{
	{"changelog", "Changelog"},
	{"lintStaged", "Formatting"},
	{"tiersGen", "Tiers gen"},
	{"linguiExtract", "Lingui extract"},
	{"goLint", "Go linting"},
	{"nativeBuild", "Native build"},
	{"oracles", Oracles},
	{"convexValidation", "Convex validation"},
	{"lint", "Lint"},
	{"typecheck", "Typecheck"},
	{"consoleCheck", "Console check"},
	{"dataLayerCheck", "Data layer check"},
	{"maestroValidation", "Maestro validation"},
	{"nextImageCheck", "Next image refs"},
	{"nextLinkCheck", "Next link check"},
	{"frontendStructure", "Frontend structure"},
	{"srp", "SRP compliance"},
	{"srpNative", "SRP native compliance"},
	{"testFiles", "Test files"},
	{"mockCheck", "Mock check"},
	{"vitestAssertions", "Vitest assertions"},
	{"testCoverage", "Test coverage"},
	{"testQuality", "Test quality"},
	{"stubTestCheck", "Stub tests"},
	{"missingTestsCheck", "Missing tests"},
	{"goMissingTestsCheck", "Go missing tests"},
	{"goTests", "Go tests"},
	{"testSubstanceCheck", "Test substance"},
	{"redundantCreatedAtCheck", "Redundant createdAt"},
	{"convexCheck", "Convex check"},
	{"buildCheck", "Build check"},
	{"bundleCheck", "Bundle check"},
	{"tests", "Tests"},
	{"e2e", EndToEnd},
}

// WritesFiles holds the features keys of the checks that change files of the
// repository. One that has started finishes, whatever is skipped: ended
// halfway, it would leave them half written.
var WritesFiles = map[string]bool{
	"lintStaged":       true,
	"tiersGen":         true,
	"linguiExtract":    true,
	"convexValidation": true,
}

// StepWritesFiles reports whether step is a check that WritesFiles.
func StepWritesFiles(step string) bool {
	for _, check := range All {
		if check.Name == step {
			return WritesFiles[check.Key]
		}
	}
	return false
}

// ByKey maps each features key to its step name.
func ByKey() map[string]string {
	names := make(map[string]string, len(All))
	for _, check := range All {
		names[check.Key] = check.Name
	}
	return names
}

// PathsMatch reports whether file is one of a suite's paths or lies under one
// of them. "apps/portal" and "apps/portal/" both mean the directory, and never
// match "apps/portal-docs/...".
func PathsMatch(paths []string, file string) bool {
	for _, path := range paths {
		dir := strings.TrimSuffix(path, "/")
		if file == dir || strings.HasPrefix(file, dir+"/") {
			return true
		}
	}
	return false
}
