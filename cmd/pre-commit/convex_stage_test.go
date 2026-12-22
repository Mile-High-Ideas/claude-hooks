//go:build !windows

package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const generatedFile = "packages/backend/convex/_generated/api.d.ts"

// convexStageRepo is a repository about to commit a new backend module, whose
// Convex CLI regenerates api.d.ts and exits with exitCode after delay. extra
// goes into its convex config and e2e into its e2eConfig.
func convexStageRepo(t *testing.T, extra, e2e, delay string, exitCode int) {
	t.Helper()
	t.Setenv("CONVEX_DEPLOY_KEY", "")
	t.Setenv("CONVEX_DEPLOYMENT", "")
	t.Cleanup(func() { reportDir = "" })
	stage := newE2ERepo(t)
	stage(".gitignore", "node_modules\nreports\n")
	stage(".pre-commit.json", fmt.Sprintf(`{
  "reportDir": "reports",
  "features": { "convexValidation": true, "e2e": true },
  "convex": { "path": "packages/backend"%s },
  "e2eConfig": { "lockFile": %q%s, "suites": [
    { "name": "portal", "paths": ["packages/backend/"], "command": "true" }
  ] }
}`, extra, filepath.Join(t.TempDir(), "e2e.lock"), e2e))
	stage(generatedFile, "old\n")
	stage("notes.md", "staged\n")
	commitAll(t)
	stage("packages/backend/convex/fleet.ts", "export const list = 1;\n")
	writeTestFile(t, "notes.md", "someone's unstaged edit\n")
	writeTestFile(t, "packages/backend/convex/other.ts", "someone's untracked file\n")
	writeTestFile(t, "packages/backend/node_modules/.bin/convex",
		fmt.Sprintf("#!/bin/sh\nsleep %s\necho regenerated > convex/_generated/api.d.ts\nexit %d\n", delay, exitCode))
}

func writeTestFile(t *testing.T, name, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
}

func commitAll(t *testing.T) {
	t.Helper()
	out, err := exec.Command("git", "-c", "user.name=t", "-c", "user.email=t@example.com",
		"commit", "-q", "-m", "a commit").CombinedOutput()
	if err != nil {
		t.Fatalf("commit: %v\n%s", err, out)
	}
}

func stagedNames(t *testing.T) string {
	t.Helper()
	files, err := getStagedFiles()
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(files, " ")
}

const stageSetting = `, "stageGenerated": ["packages/backend/convex/_generated"]`

// A commit that adds a backend module changes api.d.ts. The e2e pass has to be
// recorded for the content that is committed, or the pre-push hook finds none.
func TestE2EPassMatchesTheCommitWhenConvexRegenerates(t *testing.T) {
	for name, e2e := range map[string]string{
		"e2e starts after validation": `, "startAfter": ["convexValidation"]`,
		"e2e has no startAfter":       "",
	} {
		t.Run(name, func(t *testing.T) {
			convexStageRepo(t, stageSetting, e2e, "0.5", 0)
			if err := run(); err != nil {
				t.Fatal(err)
			}
			// What a hook that stages the folder after the run does.
			if err := stageFiles([]string{"packages/backend/convex/_generated"}); err != nil {
				t.Fatal(err)
			}
			commitAll(t)

			config, err := loadConfig()
			if err != nil {
				t.Fatal(err)
			}
			passed, err := passedSuites("HEAD", config.E2E)
			if err != nil || len(passed) != 1 {
				t.Errorf("passed suites for the commit = %v, %v; want portal", passed, err)
			}
		})
	}
}

func TestConvexValidationStagesOnlyWhatItWasTold(t *testing.T) {
	const module = "packages/backend/convex/fleet.ts"
	tests := []struct {
		name     string
		extra    string
		exitCode int
		all      bool
		want     string
	}{
		{"the configured folder, once validation passes", stageSetting, 0, false, generatedFile + " " + module},
		{"nothing without the setting", "", 0, false, module},
		{"nothing when validation fails", stageSetting, 1, false, module},
		{"nothing under --all-files, which commits nothing", stageSetting, 0, true, module},
		{"a folder that does not exist is passed over", `, "stageGenerated": ["packages/backend/missing"]`, 0, false, module},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			convexStageRepo(t, tt.extra, "", "0", tt.exitCode)
			allFiles = tt.all
			t.Cleanup(func() { allFiles = false })
			if err := run(); (err != nil) != (tt.exitCode != 0) {
				t.Fatalf("run() = %v", err)
			}
			if got := stagedNames(t); got != tt.want {
				t.Errorf("staged %q, want %q", got, tt.want)
			}
		})
	}
}

func TestLoadConfigRefusesABroadStageGenerated(t *testing.T) {
	for _, path := range []string{"", ".", "./", "/tmp/x", "..", "../other", "a/../..", ":/", "*"} {
		newE2ERepo(t)(".pre-commit.json", fmt.Sprintf(`{"convex": {"stageGenerated": [%q]}}`, path))
		if _, err := loadConfig(); err == nil || !strings.Contains(err.Error(), "convex.stageGenerated") {
			t.Errorf("stageGenerated %q: err = %v", path, err)
		}
	}
}

// Another git process may hold the index for a moment while checks run.
func TestStageGeneratedWaitsForTheIndexLock(t *testing.T) {
	stage := newE2ERepo(t)
	stage("gen/a.ts", "one\n")
	writeTestFile(t, "gen/a.ts", "two\n")
	if err := os.WriteFile(".git/index.lock", nil, 0o644); err != nil {
		t.Fatal(err)
	}
	go func() {
		time.Sleep(400 * time.Millisecond)
		_ = os.Remove(".git/index.lock")
	}()
	if err := stageGenerated([]string{"gen"}); err != nil {
		t.Fatal(err)
	}
	out, _ := exec.Command("git", "diff", "--name-only").Output()
	if len(bytes.TrimSpace(out)) != 0 {
		t.Errorf("still unstaged: %s", out)
	}
}
