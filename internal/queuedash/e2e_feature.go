package queuedash

import (
	"path/filepath"

	"github.com/milehighideas/claude-hooks/internal/jsonc"
)

// HasE2E reports whether the pre-commit config in worktree turns on the e2e
// feature (features.e2e in .pre-commit.json). Only such a run has e2e
// suites to skip, so only it gets the dashboard's Skip e2e toggle. A
// missing or unreadable config has none.
func HasE2E(worktree string) bool {
	if worktree == "" {
		return false
	}
	var config struct {
		Features struct {
			E2E bool `json:"e2e"`
		} `json:"features"`
	}
	if err := jsonc.Unmarshal(filepath.Join(worktree, ".pre-commit.json"), &config); err != nil {
		return false
	}
	return config.Features.E2E
}
