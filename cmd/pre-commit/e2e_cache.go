package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// e2ePassMaxAge is how long a recorded pass is kept. Older entries are
// pruned whenever a new pass is recorded.
const e2ePassMaxAge = 30 * 24 * time.Hour

// stagedTree writes the index as a tree object and returns its hash: the
// exact content the commit will have.
func stagedTree() (string, error) {
	output, err := exec.Command("git", "write-tree").Output()
	if err != nil {
		return "", fmt.Errorf("git write-tree: %w", err)
	}
	return strings.TrimSpace(string(output)), nil
}

// e2ePassKey identifies what a suite tests: its own config and what it
// lists as its inputs, or else the staged content of each of its paths. A run with the same key tests the same thing.
func e2ePassKey(suite E2ESuite, tree string) (string, error) {
	// What it is called and grouped with on the dashboard is no part of what it tests.
	suite.Label, suite.Group = "", ""
	config, err := json.Marshal(suite)
	if err != nil {
		return "", fmt.Errorf("encode suite %s: %w", suite.Name, err)
	}
	hash := sha256.New()
	hash.Write(config)
	if len(suite.Inputs) > 0 {
		if inputs, err := e2eInputs.read(suite, tree); err == nil {
			_, _ = fmt.Fprintf(hash, "\ninputs=%s", inputs.key()) // hash.Hash writes never fail
			return hex.EncodeToString(hash.Sum(nil)), nil
		}
	}
	for _, path := range suite.Paths {
		object, err := suiteContent(suite, tree, strings.TrimSuffix(path, "/"))
		if err != nil {
			return "", err
		}
		_, _ = fmt.Fprintf(hash, "\n%s=%s", path, object) // hash.Hash writes never fail
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// suiteContent identifies what tree holds under path, without the files the
// suite ignores: a commit that changes only those must find the pass of the
// commit before it. Without ignored files it is path's own object.
func suiteContent(suite E2ESuite, tree, path string) (string, error) {
	if len(suite.Ignore) == 0 {
		return treeObject(tree, path)
	}
	output, err := exec.Command("git", "ls-tree", "-r", "-z", "--full-tree", tree, "--", path).Output()
	if err != nil {
		return "", fmt.Errorf("git ls-tree %s -- %s: %w", tree, path, err)
	}
	if len(output) == 0 {
		return "-", nil
	}
	hash := sha256.New()
	for _, entry := range strings.Split(strings.TrimSuffix(string(output), "\x00"), "\x00") {
		// "<mode> <type> <object>\t<file>"
		_, file, _ := strings.Cut(entry, "\t")
		if _, ignored := suite.files().Match(file); !ignored {
			_, _ = fmt.Fprintf(hash, "%s\x00", entry) // hash.Hash writes never fail
		}
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// treeObject is the hash of path in tree, or "-" when tree has no such path.
func treeObject(tree, path string) (string, error) {
	output, err := exec.Command("git", "rev-parse", "--verify", "--quiet", tree+":"+path).Output()
	if err == nil {
		return strings.TrimSpace(string(output)), nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
		return "-", nil
	}
	return "", fmt.Errorf("git rev-parse %s:%s: %w", tree, path, err)
}

// e2ePassStore is the directory of recorded passes, next to the lock file so
// every repo and worktree on the machine shares it.
func e2ePassStore(config E2EConfig) string {
	return filepath.Join(filepath.Dir(e2eLockPath(config)), "e2e-passes")
}

// passedBefore reports whether a pass was recorded for key.
func passedBefore(store, key string) bool {
	_, err := os.Stat(filepath.Join(store, key))
	return err == nil
}

// recordPass notes that the suite passed on key, and prunes old entries.
func recordPass(store, key string, suite E2ESuite) error {
	if err := os.MkdirAll(store, 0o755); err != nil {
		return fmt.Errorf("create e2e pass store: %w", err)
	}
	note := fmt.Sprintf("%s passed at %s\n", suite.Name, time.Now().Format(time.RFC3339))
	if err := os.WriteFile(filepath.Join(store, key), []byte(note), 0o644); err != nil {
		return fmt.Errorf("record e2e pass: %w", err)
	}
	pruneOldPasses(store, time.Now().Add(-e2ePassMaxAge))
	return nil
}

// pruneOldPasses removes passes recorded before cutoff. Failures are ignored:
// a stale entry only costs a few bytes.
func pruneOldPasses(store string, cutoff time.Time) {
	entries, err := os.ReadDir(store)
	if err != nil {
		return
	}
	for _, entry := range entries {
		info, err := entry.Info()
		if err == nil && info.ModTime().Before(cutoff) {
			_ = os.Remove(filepath.Join(store, entry.Name()))
		}
	}
}
