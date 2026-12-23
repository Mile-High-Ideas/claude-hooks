package queuedash

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/milehighideas/claude-hooks/internal/jsonc"
)

// suiteInfo is what a repository's config calls its e2e suites, by step name.
type suiteInfo map[string]E2ESuite

// suite is what is known about step; one the config does not have goes by the
// name in the step.
func (s suiteInfo) suite(step string) E2ESuite {
	if suite, ok := s[step]; ok {
		return suite
	}
	return E2ESuite{Step: step, Name: strings.TrimPrefix(step, e2ePrefix)}
}

// suiteInfoIn reads the e2e suites of a config. fallback fills in the label and
// the group of a suite that has none there.
func suiteInfoIn(config planConfig, fallback suiteInfo) suiteInfo {
	out := suiteInfo{}
	for _, suite := range config.E2E.Suites {
		step := e2ePrefix + suite.Name
		known := fallback[step]
		info := E2ESuite{Step: step, Name: suite.Label, Group: suite.Group}
		if info.Name == "" {
			info.Name = known.Name
		}
		if info.Name == "" {
			info.Name = suite.Name
		}
		if info.Group == "" {
			info.Group = known.Group
		}
		out[step] = info
	}
	return out
}

// lacksInfo reports whether some e2e suite of config has no label or no group.
func (config planConfig) lacksInfo() bool {
	for _, suite := range config.E2E.Suites {
		if suite.Label == "" || suite.Group == "" {
			return true
		}
	}
	return false
}

// suiteInfoFor is what worktree's config calls its e2e suites. A branch from
// before the repository named or grouped them gets that from its default
// branch, so that the page is the same for every commit.
func (c *Collector) suiteInfoFor(repoKey, worktree string, now time.Time) suiteInfo {
	var config planConfig
	if err := jsonc.Unmarshal(filepath.Join(worktree, ".pre-commit.json"), &config); err != nil {
		return c.defaultSuites(repoKey, worktree, now)
	}
	if !config.lacksInfo() {
		return suiteInfoIn(config, nil)
	}
	return suiteInfoIn(config, c.defaultSuites(repoKey, worktree, now))
}

// defaultSuitesTTL is how long the default branch's config is taken to stay the
// same.
const defaultSuitesTTL = 5 * time.Minute

type cachedSuites struct {
	at     time.Time
	suites suiteInfo
}

// defaultSuites reads the e2e suites on the repository's default branch, as it
// was last fetched, or none.
func (c *Collector) defaultSuites(repoKey, worktree string, now time.Time) suiteInfo {
	if cached, ok := c.defaults[repoKey]; ok && now.Sub(cached.at) < defaultSuitesTTL {
		return cached.suites
	}
	if _, err := os.Stat(worktree); err != nil {
		// Removed since: says nothing about the repository's other runs.
		return nil
	}
	var suites suiteInfo
	for _, ref := range []string{"origin/HEAD", "origin/main", "origin/master"} {
		data, err := showFile(worktree, ref, ".pre-commit.json")
		if err != nil {
			continue
		}
		var config planConfig
		if jsonc.UnmarshalBytes(data, &config) == nil {
			suites = suiteInfoIn(config, nil)
		}
		break
	}
	c.defaults[repoKey] = cachedSuites{at: now, suites: suites}
	return suites
}

// showFile reads path as it is in ref.
func showFile(worktree, ref, path string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "git", "--no-optional-locks", "-C", worktree, "show", ref+":"+path).Output()
}
