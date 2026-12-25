package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// indexLockWait is how long staging waits for another git process to let go of
// the index: other checks run at the same time, and some of them use it.
const indexLockWait = 10 * time.Second

// validateStageGenerated rejects a convex.stageGenerated path that could take
// in more than a folder the project generates: the repository itself, anything
// outside it, or a pattern.
func validateStageGenerated(paths []string) error {
	for _, path := range paths {
		if !filepath.IsLocal(path) || filepath.Clean(path) == "." || strings.ContainsAny(path, ":*?[") {
			return fmt.Errorf("convex.stageGenerated: %q must be a folder or file inside the repository", path)
		}
	}
	return nil
}

// stageGenerated stages paths, which Convex validation has just regenerated,
// so the commit carries them and the end-to-end suites record their passes for
// the content that is committed. A path that does not exist is passed over.
func stageGenerated(paths []string) error {
	var existing []string
	for _, path := range paths {
		if _, err := os.Stat(path); err == nil {
			existing = append(existing, path)
		}
	}
	deadline := time.Now().Add(indexLockWait)
	for {
		err := stageFiles(existing)
		if err == nil {
			return nil
		}
		if !strings.Contains(err.Error(), "index.lock") || time.Now().After(deadline) {
			return fmt.Errorf("stage what Convex validation regenerated: %w", err)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// e2eStartAfter is the checks the end-to-end suites wait for: those configured,
// those that stage files, and on a small machine the other heavy ones.
func e2eStartAfter(config *Config) []string {
	names := slices.Clone(config.E2E.StartAfter)
	for _, check := range append(stagingChecks(config), heavyChecksBefore("e2e")...) {
		if !slices.Contains(names, check) {
			names = append(names, check)
		}
	}
	return names
}

// stagingChecks is Convex validation when it stages files. Every end-to-end
// suite waits for it, whatever its own order says, since a pass is recorded for
// what is staged when the suites start.
func stagingChecks(config *Config) []string {
	if len(config.Convex.StageGenerated) == 0 {
		return nil
	}
	return []string{"convexValidation"}
}
