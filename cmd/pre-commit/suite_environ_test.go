package main

import (
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// What happened on 2026-12-23: a suite downloaded a library with git from inside
// a commit, and the library's files replaced everything staged for it.
func TestSuitesDoNotGetTheCommitsGitVariables(t *testing.T) {
	for _, name := range gitRepoEnv {
		t.Setenv(name, "/repo/.git")
	}
	t.Setenv("GIT_AUTHOR_NAME", "Test")
	env := suiteEnviron(map[string]string{"E2E_SLOT": "2"})
	for _, kv := range env {
		if name, _, _ := strings.Cut(kv, "="); slices.Contains(gitRepoEnv, name) {
			t.Errorf("a suite gets %s", kv)
		}
	}
	for _, want := range []string{"GIT_AUTHOR_NAME=Test", "E2E_SLOT=2"} {
		if !slices.Contains(env, want) {
			t.Errorf("a suite does not get %s", want)
		}
	}
}

// A newer git may tie itself to a repository with more variables.
func TestGitRepoEnvHasEveryVariableGitNames(t *testing.T) {
	out, err := exec.Command("git", "rev-parse", "--local-env-vars").Output()
	if err != nil {
		t.Skipf("git: %v", err)
	}
	for _, name := range strings.Fields(string(out)) {
		if !slices.Contains(gitRepoEnv, name) {
			t.Errorf("gitRepoEnv lacks %s", name)
		}
	}
}
