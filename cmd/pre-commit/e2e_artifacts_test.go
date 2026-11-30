package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckE2EKeepsArtifactsOfAFailedSuite(t *testing.T) {
	reportDir = t.TempDir()
	t.Cleanup(func() { reportDir = "" })
	suiteDir := t.TempDir()
	shot := filepath.Join(suiteDir, "test-results", "edit-job-chromium", "test-failed-1.png")
	if err := os.MkdirAll(filepath.Dir(shot), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(shot, []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	config := E2EConfig{
		LockFile: filepath.Join(t.TempDir(), "e2e.lock"),
		Suites: []E2ESuite{
			{Name: "portal", Paths: []string{"apps/portal"}, Dir: suiteDir, Command: "false",
				Artifacts: []string{"test-results", "playwright-report"}},
			{Name: "web", Paths: []string{"apps/web"}, Dir: suiteDir, Command: "true",
				Artifacts: []string{"test-results"}},
		},
	}

	_ = checkE2E(&bytes.Buffer{}, []string{"apps/portal/a.ts", "apps/web/b.ts"}, false, config)

	kept := filepath.Join(reportDir, "e2e", "portal", "artifacts", "test-results", "edit-job-chromium", "test-failed-1.png")
	if body, err := os.ReadFile(kept); err != nil || string(body) != "png" {
		t.Errorf("failed suite's screenshot not kept: %q, %v", body, err)
	}
	if _, err := os.Stat(filepath.Join(reportDir, "e2e", "web", "artifacts")); err == nil {
		t.Error("copied artifacts of a suite that passed")
	}
}

func TestArtifactRelRefusesPathsOutsideTheSuite(t *testing.T) {
	tests := []struct {
		in   string
		want string
		ok   bool
	}{
		{"test-results", "test-results", true},
		{"./out/../report", "report", true},
		{"../secrets", "", false},
		{"/etc", "", false},
		{".", "", false},
	}
	for _, tt := range tests {
		got, err := artifactRel(tt.in)
		if (err == nil) != tt.ok || got != tt.want {
			t.Errorf("artifactRel(%q) = %q, %v; want %q ok=%v", tt.in, got, err, tt.want, tt.ok)
		}
	}
}

func TestCopyArtifactTreeStopsAtTheBudget(t *testing.T) {
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "big.webm"), bytes.Repeat([]byte("x"), 10), 0o644); err != nil {
		t.Fatal(err)
	}
	budget := int64(5)
	err := copyArtifactTree(src, filepath.Join(t.TempDir(), "out"), &budget)
	if err == nil || !strings.Contains(err.Error(), "stopped") {
		t.Errorf("err = %v, want a budget stop", err)
	}
	budget = 5
	if err := copyArtifactTree(filepath.Join(src, "missing"), t.TempDir(), &budget); err != nil {
		t.Errorf("missing artifact: %v, want nil", err)
	}
}
