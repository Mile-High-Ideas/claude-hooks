package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func ignoringConfig(t *testing.T) E2EConfig {
	t.Helper()
	config := E2EConfig{
		LockFile: filepath.Join(t.TempDir(), "e2e.lock"),
		Ignore:   []string{".changelog/", "*.test.*"},
		Suites: []E2ESuite{
			{Name: "portal", Paths: []string{"apps/portal/"}, Command: "true"},
			{Name: "mobile", Paths: []string{"apps/mobile/", "packages/backend/"}, Ignore: []string{"*.md"}, Command: "true"},
			{Name: "elsewhere", Paths: []string{"apps/mobile/"}, OS: []string{"plan9"}, Command: "false"},
		},
	}
	if err := shareE2EIgnore(&config); err != nil {
		t.Fatal(err)
	}
	return config
}

func TestCheckE2ESaysWhyEachSuiteRuns(t *testing.T) {
	stage := newE2ERepo(t)
	stage("apps/mobile/a.ts", "a")
	var out bytes.Buffer
	files := []string{"apps/mobile/a.ts", "apps/mobile/a.test.ts", "packages/backend/b.ts", "packages/backend/c.ts", "apps/portal/a.test.tsx", "apps/portal/.changelog/x.txt"}
	if err := checkE2E(&out, files, false, ignoringConfig(t)); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"  ℹ End-to-end tests portal does not run: no matching files; 2 ignored\n",
		"  ℹ End-to-end tests mobile runs for: apps/mobile (1 file), packages/backend (2 files); 1 ignored\n",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "elsewhere") {
		t.Errorf("a suite for another system is mentioned:\n%s", out.String())
	}
}

func TestIgnoreIsSharedAndAddedTo(t *testing.T) {
	config := ignoringConfig(t)
	if got := strings.Join(config.Suites[0].Ignore, " "); got != ".changelog/ *.test.*" {
		t.Errorf("portal ignores %q", got)
	}
	if got := strings.Join(config.Suites[1].Ignore, " "); got != ".changelog/ *.test.* *.md" {
		t.Errorf("mobile ignores %q", got)
	}
	bad := E2EConfig{Suites: []E2ESuite{{Name: "web", Ignore: []string{"**/*.md"}}}}
	if err := shareE2EIgnore(&bad); err == nil || !strings.Contains(err.Error(), "web") {
		t.Errorf("a bad pattern: %v, want an error naming the suite", err)
	}
}

// A commit that changes only ignored files runs no suite, so it must find the
// pass of the commit before it, or CI would run the suite again.
func TestE2EPassKeyLeavesOutIgnoredFiles(t *testing.T) {
	stage := newE2ERepo(t)
	mobile := ignoringConfig(t).Suites[1]
	stage("apps/mobile/a.ts", "one")
	stage("packages/backend/b.ts", "one")
	key := func(suite E2ESuite) string {
		t.Helper()
		tree, err := stagedTree()
		if err != nil {
			t.Fatal(err)
		}
		k, err := e2ePassKey(suite, tree)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	first := key(mobile)
	stage("apps/mobile/.changelog/x.txt", "fix: x")
	stage("apps/mobile/a.test.ts", "test")
	stage("packages/backend/README.md", "docs")
	if key(mobile) != first {
		t.Error("ignored files changed the key")
	}
	stage("apps/mobile/b.ts", "new")
	if key(mobile) == first {
		t.Error("a new source file kept the key")
	}
	other := mobile
	other.Ignore = nil
	if key(other) == key(mobile) {
		t.Error("a pass with ignored files counts for a suite that ignores none")
	}
}

// A repository that sets no ignore keeps the passes it has recorded.
func TestASuiteWithoutIgnoreEncodesAsBefore(t *testing.T) {
	encoded, err := json.Marshal(E2ESuite{Name: "web"})
	if err != nil || strings.Contains(string(encoded), "ignore") {
		t.Errorf("encoded %s, %v", encoded, err)
	}
}
