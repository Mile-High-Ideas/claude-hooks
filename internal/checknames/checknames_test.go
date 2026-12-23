package checknames

import "testing"

func TestAllNamesAreUnique(t *testing.T) {
	keys, names := map[string]bool{}, map[string]bool{}
	for _, check := range All {
		if check.Key == "" || check.Name == "" || keys[check.Key] || names[check.Name] {
			t.Errorf("blank or repeated check: %+v", check)
		}
		keys[check.Key], names[check.Name] = true, true
	}
	if got := ByKey()["oracles"]; got != Oracles {
		t.Errorf("ByKey()[oracles] = %q", got)
	}
}

func TestStepWritesFiles(t *testing.T) {
	known := ByKey()
	for key := range WritesFiles {
		if known[key] == "" {
			t.Errorf("no check has the key %q", key)
		} else if !StepWritesFiles(known[key]) {
			t.Errorf("StepWritesFiles(%q) = false", known[key])
		}
	}
	for _, step := range []string{"Lint", "Tests portal", "no such step"} {
		if StepWritesFiles(step) {
			t.Errorf("StepWritesFiles(%q) = true", step)
		}
	}
}

func TestPathsMatch(t *testing.T) {
	paths := []string{"apps/portal/", "packages/ui", "bun.lockb"}
	tests := map[string]bool{
		"apps/portal/a.ts":      true,
		"packages/ui/b.ts":      true,
		"bun.lockb":             true,
		"apps/portal-docs/a.md": false,
		"tools/bun.lockb":       false,
	}
	for file, want := range tests {
		if got := PathsMatch(paths, file); got != want {
			t.Errorf("PathsMatch(%s) = %v, want %v", file, got, want)
		}
	}
}
