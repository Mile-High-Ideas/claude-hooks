package queuedash

import (
	"os"
	"path/filepath"
	"testing"
)

func TestHasE2E(t *testing.T) {
	tests := []struct {
		name   string
		config string
		want   bool
	}{
		{"e2e on", `{ "features": { "e2e": true } }`, true},
		{"comments allowed", "{\n  // checks\n  \"features\": { \"lint\": true, \"e2e\": true }\n}", true},
		// A repo with lint and typecheck but no e2e suites, as upc-me is.
		{"no e2e feature", `{ "features": { "lint": true, "typecheck": true }, "ignore": ["e2e/"] }`, false},
		{"e2e off", `{ "features": { "e2e": false } }`, false},
		{"no config", "", false},
		{"broken config", `{ "features": `, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if tt.config != "" {
				if err := os.WriteFile(filepath.Join(dir, ".pre-commit.json"), []byte(tt.config), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if got := HasE2E(dir); got != tt.want {
				t.Errorf("HasE2E = %v, want %v", got, tt.want)
			}
		})
	}
	if HasE2E("") {
		t.Error("a run with no worktree has no e2e")
	}
}
