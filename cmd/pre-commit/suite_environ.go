package main

import (
	"os"
	"slices"
	"strings"
)

// gitRepoEnv are the variables that tie git to one repository and its index, as
// `git rev-parse --local-env-vars` lists them. git sets some of them for hooks.
var gitRepoEnv = []string{
	"GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_CONFIG", "GIT_CONFIG_PARAMETERS",
	"GIT_CONFIG_COUNT", "GIT_OBJECT_DIRECTORY", "GIT_DIR", "GIT_WORK_TREE",
	"GIT_IMPLICIT_WORK_TREE", "GIT_GRAFT_FILE", "GIT_INDEX_FILE",
	"GIT_NO_REPLACE_OBJECTS", "GIT_REPLACE_REF_BASE", "GIT_PREFIX",
	"GIT_SHALLOW_FILE", "GIT_COMMON_DIR",
}

// suiteEnviron is the environment for a test suite: this process's with env
// over it, less git's own. A suite may run git in another repository, as `pod
// install` does to download a library. With the commit's index in the
// environment, that writes the library's files into it, and the commit then
// deletes everything else.
func suiteEnviron(env map[string]string) []string {
	out := slices.DeleteFunc(os.Environ(), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.Contains(gitRepoEnv, name)
	})
	for name, value := range env {
		out = append(out, name+"="+value)
	}
	return out
}
