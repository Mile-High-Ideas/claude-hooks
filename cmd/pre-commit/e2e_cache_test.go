//go:build !windows

package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// newE2ERepo makes a git repository in a temp dir, makes it the working
// directory for the test, and returns a function that writes and stages a file.
func newE2ERepo(t *testing.T) func(name, content string) {
	t.Helper()
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q", "-b", "main")

	original, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(original) })

	return func(name, content string) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		git("add", name)
	}
}

func TestE2EPassKeyFollowsTheSuitesInputs(t *testing.T) {
	stage := newE2ERepo(t)
	suite := E2ESuite{Name: "web", Paths: []string{"apps/web/", "package.json"}, Command: "true"}
	stage("apps/web/a.ts", "one")
	stage("docs/readme.md", "one")

	key := func(s E2ESuite) string {
		t.Helper()
		tree, err := stagedTree()
		if err != nil {
			t.Fatal(err)
		}
		k, err := e2ePassKey(s, tree)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	first := key(suite)

	stage("docs/readme.md", "two")
	if key(suite) != first {
		t.Error("a file outside the suite's paths changed its key")
	}

	stage("package.json", "{}")
	afterRootFile := key(suite)
	if afterRootFile == first {
		t.Error("adding a listed root file kept the key")
	}

	stage("apps/web/a.ts", "two")
	if key(suite) == afterRootFile {
		t.Error("a change under the suite's paths kept the key")
	}

	changedArgs := suite
	changedArgs.Args = []string{"--project=firefox"}
	if key(changedArgs) == key(suite) {
		t.Error("a change to the suite's command kept the key")
	}
}

func TestCheckE2ESkipsASuiteThatPassedOnTheSameContent(t *testing.T) {
	stage := newE2ERepo(t)
	stage("apps/web/a.ts", "one")
	reportDir = t.TempDir()
	t.Cleanup(func() { reportDir = "" })
	runs := filepath.Join(t.TempDir(), "runs.txt")
	config := E2EConfig{
		LockFile:    filepath.Join(t.TempDir(), "e2e.lock"),
		CachePasses: true,
		Suites: []E2ESuite{
			{Name: "web", Paths: []string{"apps/web/"}, Command: "sh", Args: []string{"-c", "echo web >> " + runs}},
			{Name: "broken", Paths: []string{"apps/web/"}, Command: "sh", Args: []string{"-c", "echo broken >> " + runs + "; exit 1"}},
		},
	}
	files := []string{"apps/web/a.ts"}

	_ = checkE2E(&bytes.Buffer{}, files, false, config)
	var second bytes.Buffer
	_ = checkE2E(&second, files, false, config)

	if got := readLines(t, runs); strings.Join(got, ",") != "web,broken,broken" {
		t.Errorf("runs %v: the passing suite should run once, the failing one every time", got)
	}
	if !strings.Contains(second.String(), "✅ End-to-end tests web (") || !strings.Contains(second.String(), ", skipped)") {
		t.Errorf("a cached pass should print a skipped step:\n%s", second.String())
	}

	stage("apps/web/a.ts", "two")
	_ = checkE2E(&bytes.Buffer{}, files, false, config)
	if got := readLines(t, runs); strings.Count(strings.Join(got, ","), "web") != 2 {
		t.Errorf("runs %v: new content should run the suite again", got)
	}
}

func TestCheckE2EDoesNotCacheWithoutTheSetting(t *testing.T) {
	stage := newE2ERepo(t)
	stage("apps/web/a.ts", "one")
	runs := filepath.Join(t.TempDir(), "runs.txt")
	config := E2EConfig{
		LockFile: filepath.Join(t.TempDir(), "e2e.lock"),
		Suites:   []E2ESuite{{Name: "web", Paths: []string{"apps/web/"}, Command: "sh", Args: []string{"-c", "echo web >> " + runs}}},
	}

	_ = checkE2E(&bytes.Buffer{}, []string{"apps/web/a.ts"}, false, config)
	_ = checkE2E(&bytes.Buffer{}, []string{"apps/web/a.ts"}, false, config)

	if got := readLines(t, runs); len(got) != 2 {
		t.Errorf("runs %v, want 2", got)
	}
}

func TestCheckE2EPassesTheChangedFiles(t *testing.T) {
	out := filepath.Join(t.TempDir(), "changed.txt")
	suite := E2ESuite{Name: "web", Paths: []string{"apps/web/"}, Command: "sh",
		Args: []string{"-c", `if [ -n "$E2E_CHANGED_FILES" ]; then cat "$E2E_CHANGED_FILES"; else echo unset; fi > ` + out}}
	config := E2EConfig{LockFile: filepath.Join(t.TempDir(), "e2e.lock"), Suites: []E2ESuite{suite}}

	if err := checkE2E(&bytes.Buffer{}, []string{"apps/web/a.ts", "apps/web/b.ts", "docs/c.md"}, false, config); err != nil {
		t.Fatal(err)
	}
	if got := readLines(t, out); strings.Join(got, ",") != "apps/web/a.ts,apps/web/b.ts,docs/c.md" {
		t.Errorf("changed files %v", got)
	}

	if err := checkE2E(&bytes.Buffer{}, nil, true, config); err != nil {
		t.Fatal(err)
	}
	if got := readLines(t, out); strings.Join(got, ",") != "unset" {
		t.Errorf("--all-files should leave E2E_CHANGED_FILES unset, got %v", got)
	}
}

func TestCheckE2EWaitsForTheLockOncePerCheck(t *testing.T) {
	lockFile := filepath.Join(t.TempDir(), "e2e.lock")
	held, _, err := waitForE2ELock(&bytes.Buffer{}, []string{lockFile}, time.Now().Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = held.Close() }()
	config := E2EConfig{
		LockFile:        lockFile,
		LockWaitSeconds: 1,
		Suites: []E2ESuite{
			{Name: "web", Paths: []string{"apps/"}, Command: "true"},
			{Name: "ios", Paths: []string{"apps/"}, Command: "true"},
			{Name: "android", Paths: []string{"apps/"}, Command: "true"},
		},
	}

	started := time.Now()
	err = checkE2E(&bytes.Buffer{}, []string{"apps/a.ts"}, false, config)

	if err == nil {
		t.Fatal("expected the held lock to fail the check")
	}
	// One 1s wait, rounded up to the 2s retry interval. Per-suite waits
	// would take three times that.
	if elapsed := time.Since(started); elapsed > 4*time.Second {
		t.Errorf("took %s: each suite waited for the lock on its own", elapsed)
	}
}

func readLines(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Fields(string(data))
}

// A suite skipped on request never ran, so it must not record a pass: the
// pass store is what posts local-e2e/<suite> for the commit's content.
func TestCheckE2ERecordsNoPassForASuiteSkippedOnRequest(t *testing.T) {
	stage := newE2ERepo(t)
	stage("apps/web/a.ts", "one")
	reportDir = t.TempDir()
	t.Cleanup(func() { reportDir = "" })
	runs := filepath.Join(t.TempDir(), "runs.txt")
	config := E2EConfig{
		LockFile:    filepath.Join(t.TempDir(), "e2e.lock"),
		CachePasses: true,
		Suites: []E2ESuite{
			{Name: "web", Paths: []string{"apps/web/"}, Command: "sh", Args: []string{"-c", "echo web >> " + runs}},
		},
	}
	files := []string{"apps/web/a.ts"}

	previous := steps
	steps = newStepControl("", []string{"End-to-end tests"})
	var skipped bytes.Buffer
	err := checkE2E(&skipped, files, false, config)
	steps = previous
	if err != nil {
		t.Fatalf("a skipped suite should not fail the check: %v", err)
	}
	if !strings.Contains(skipped.String(), "⏩ End-to-end tests web skipped on request") {
		t.Errorf("want the skipped-on-request line:\n%s", skipped.String())
	}
	if entries, _ := os.ReadDir(e2ePassStore(config)); len(entries) != 0 {
		t.Errorf("a skipped suite recorded %d passes", len(entries))
	}

	_ = checkE2E(&bytes.Buffer{}, files, false, config)
	if got := readLines(t, runs); len(got) != 1 {
		t.Errorf("runs %v: the next run of the same content should run the suite", got)
	}
}
