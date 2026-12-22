package main

import (
	"context"
	"io"

	"github.com/milehighideas/claude-hooks/internal/commitqueue"
)

// commitWithoutChecks makes the commit of a run whose checks someone asked
// to skip: what is staged, with git's --no-verify, holding no slot. No hook
// check runs, so nothing records a pass for it. The log line marks the run
// "checks skipped" on the dashboard and in its history.
func commitWithoutChecks(ctx context.Context, worktree string, gitArgs, env []string, log io.Writer) int {
	say(log, "[run-commit] all checks skipped on request: committing with --no-verify\n")
	return gitCommit(ctx, worktree, append([]string{"--no-verify"}, gitArgs...), env, log)
}

// skipAllChecks asks this repo's waiting run name to commit now without any
// check. Like every skip it is the person's call: an agent's shell is refused.
func skipAllChecks(name string, out, errOut io.Writer) int {
	if isAgentShell() {
		say(errOut, "commit-queue skip refused: an agent may not skip a run's checks. Ask the person to skip them from their own terminal or the dashboard.\n")
		return 1
	}
	q, _, repo, err := openQueue(".", 0)
	if err != nil {
		say(errOut, "%v\n", err)
		return 1
	}
	if err := q.SkipChecks(commitqueue.RunRef{Name: name, Repo: repo.CommonDir}); err != nil {
		say(errOut, "%v\n", err)
		return 1
	}
	say(out, "[commit-queue] %s commits now, without any checks\n", name)
	return 0
}
