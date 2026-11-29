//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestE2ESuitesToRun(t *testing.T) {
	portal := E2ESuite{Name: "portal", Paths: []string{"apps/portal", "packages/", "package.json", "bun.lockb"}}
	mobile := E2ESuite{Name: "mobile", Paths: []string{"apps/mobile"}, OS: []string{"darwin"}}
	suites := []E2ESuite{portal, mobile}

	tests := []struct {
		name  string
		files []string
		all   bool
		goos  string
		want  []string
	}{
		{"nothing staged", nil, false, "darwin", nil},
		{"a portal file", []string{"apps/portal/app/page.tsx"}, false, "darwin", []string{"portal"}},
		{"a shared package", []string{"packages/backend/convex/x.ts"}, false, "darwin", []string{"portal"}},
		{"both apps", []string{"apps/mobile/a.ts", "apps/portal/b.ts"}, false, "darwin", []string{"portal", "mobile"}},
		{"a darwin-only suite on linux", []string{"apps/mobile/a.ts", "apps/portal/b.ts"}, false, "linux", []string{"portal"}},
		{"a prefix of a path is not under it", []string{"apps/portal-docs/readme.md"}, false, "darwin", nil},
		{"unrelated files", []string{"README.md", "scripts/x.sh"}, false, "darwin", nil},
		{"a root file listed by name", []string{"bun.lockb"}, false, "darwin", []string{"portal"}},
		{"the root package.json", []string{"package.json"}, false, "darwin", []string{"portal"}},
		{"a nested package.json is not the root one", []string{"tools/x/package.json"}, false, "darwin", nil},
		{"--all-files runs every suite", nil, true, "darwin", []string{"portal", "mobile"}},
		{"--all-files still honours os", nil, true, "linux", []string{"portal"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []string
			for _, suite := range e2eSuitesToRun(tt.files, suites, tt.all, tt.goos) {
				got = append(got, suite.Name)
			}
			if strings.Join(got, ",") != strings.Join(tt.want, ",") {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestRunWithTimeoutPassesEnvAndDir(t *testing.T) {
	dir := t.TempDir()
	output, err := runWithTimeout(dir, map[string]string{"E2E_GREETING": "hello"}, 10*time.Second,
		"sh", "-c", `echo "$E2E_GREETING from $(basename "$PWD")"`)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if want := "hello from " + filepath.Base(dir); strings.TrimSpace(output) != want {
		t.Errorf("output %q, want %q", output, want)
	}
}

func TestRunWithTimeoutKillsTheWholeProcessGroup(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "child-survived")
	start := time.Now()
	// The child outlives its parent shell unless the whole group is killed.
	_, err := runWithTimeout("", nil, 500*time.Millisecond,
		"sh", "-c", "(sleep 2; touch "+marker+") & sleep 30")

	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("expected a timeout, got %v", err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Errorf("took %s to give up", elapsed)
	}
	time.Sleep(2500 * time.Millisecond)
	if _, statErr := os.Stat(marker); statErr == nil {
		t.Error("a child process kept running after the timeout")
	}
}

func TestWaitForE2ELockWaitsForTheHolder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "locks", "e2e.lock")
	held, err := waitForE2ELock(path, time.Second)
	if err != nil {
		t.Fatalf("first lock: %v", err)
	}

	if _, err := waitForE2ELock(path, 100*time.Millisecond); err == nil {
		t.Fatal("took a lock another run holds")
	}

	go func() {
		time.Sleep(300 * time.Millisecond)
		_ = held.Close()
	}()
	second, err := waitForE2ELock(path, 10*time.Second)
	if err != nil {
		t.Fatalf("did not get the lock once it was released: %v", err)
	}
	_ = second.Close()
}

func TestCheckE2EReportsEachSuite(t *testing.T) {
	reportDir = t.TempDir()
	t.Cleanup(func() { reportDir = "" })
	config := E2EConfig{
		LockFile: filepath.Join(t.TempDir(), "e2e.lock"),
		Suites: []E2ESuite{
			{Name: "Portal", Paths: []string{"apps/portal"}, Command: "sh", Args: []string{"-c", "echo all 38 passed"}},
			{Name: "Mobile App", Paths: []string{"apps/mobile"}, Command: "sh", Args: []string{"-c", "echo Error: sign-in failed; exit 1"}},
			{Name: "Docs", Paths: []string{"docs"}, Command: "false"},
		},
	}

	err := checkE2E([]string{"apps/portal/a.ts", "apps/mobile/b.ts"}, false, config)

	if err == nil || !strings.Contains(err.Error(), "Mobile App") || strings.Contains(err.Error(), "Portal") {
		t.Fatalf("expected only the mobile suite to fail, got %v", err)
	}
	full, readErr := os.ReadFile(filepath.Join(reportDir, "e2e", "portal", "fullreport.txt"))
	if readErr != nil || !strings.Contains(string(full), "all 38 passed") {
		t.Errorf("portal report: %q, %v", full, readErr)
	}
	findings, readErr := os.ReadFile(filepath.Join(reportDir, "e2e", "mobile-app", "findings.txt"))
	if readErr != nil || !strings.Contains(string(findings), "sign-in failed") {
		t.Errorf("mobile findings: %q, %v", findings, readErr)
	}
	if _, statErr := os.Stat(filepath.Join(reportDir, "e2e", "docs")); statErr == nil {
		t.Error("ran a suite whose paths did not change")
	}
}

func TestCheckE2EWithNothingAffected(t *testing.T) {
	config := E2EConfig{Suites: []E2ESuite{{Name: "portal", Paths: []string{"apps/portal"}, Command: "false"}}}
	if err := checkE2E([]string{"README.md"}, false, config); err != nil {
		t.Errorf("expected no run, got %v", err)
	}
}
