package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/milehighideas/claude-hooks/internal/commitqueue"
)

// commitWithoutChecks makes the commit of a run whose checks someone asked
// to skip, with git's --no-verify: what was staged when its checks began, or
// what is staged now when none has. It holds no slot. No hook check runs, so
// nothing records a pass for it. The log line marks the run "checks skipped" on
// the dashboard and in its history.
//
// A running commit gets here only when its hooks failed all the same: a check
// outside pre-commit, or a pre-commit too old to know the request.
func commitWithoutChecks(ctx context.Context, q *commitqueue.Queue, ref commitqueue.RunRef, staged *stagedIndex, gitArgs, env []string, log io.Writer) int {
	say(log, "[run-commit] all checks skipped on request: committing with --no-verify\n")
	if err := staged.restore(); err != nil {
		say(log, "[run-commit] could not go back to what was staged when the checks began: %v\n", err)
		return 1
	}
	started := func(pid int) func() { return recordCommit(q, ref, pid, log) }
	return gitCommit(ctx, staged.worktree, append([]string{"--no-verify"}, gitArgs...), env, started, log)
}

// checksSkipAsked reports whether someone asked to skip the run's checks.
// Called once the run has let go of its slot, it misses no accepted request.
func checksSkipAsked(q *commitqueue.Queue, ref commitqueue.RunRef) bool {
	ctl, err := q.ReadControl(ref)
	return err == nil && ctl.SkipChecks
}

// stagedIndex is a worktree's git index as it was before the run's checks
// first started. A check that was cut short may have staged half of what it
// rewrites, and that must not be committed.
type stagedIndex struct {
	worktree string
	path     string
	content  []byte
	head     string
}

// save keeps the index, the first time it is called. Failing to is no reason
// to stop the commit: it then only cannot be made without its checks.
func (s *stagedIndex) save(log io.Writer) {
	if s.content != nil {
		return
	}
	path, err := gitOutput(s.worktree, "rev-parse", "--git-path", "index")
	if err != nil {
		say(log, "[run-commit] could not note what is staged: %v\n", err)
		return
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(s.worktree, path)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		say(log, "[run-commit] could not note what is staged: %v\n", err)
		return
	}
	// Empty in a repository without a commit.
	s.head, _ = gitOutput(s.worktree, "rev-parse", "--verify", "-q", "HEAD")
	s.path, s.content = path, content
}

// commitNotMade reports whether HEAD is where it was at save, so committing
// again cannot make the commit twice. Without a save it is not known.
func (s *stagedIndex) commitNotMade() bool {
	if s.content == nil {
		return false
	}
	head, _ := gitOutput(s.worktree, "rev-parse", "--verify", "-q", "HEAD")
	return head == s.head
}

// restore puts the saved index back, through git's own lock file, so it never
// writes under a git command in progress. Files in the worktree stay as they
// are. Without a save the checks never started, and there is nothing to undo.
func (s *stagedIndex) restore() error {
	if s.content == nil {
		return nil
	}
	lock := s.path + ".lock"
	file, err := os.OpenFile(lock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("lock the index: %w", err)
	}
	_, err = file.Write(s.content)
	if err = errors.Join(err, file.Close()); err == nil {
		err = os.Rename(lock, s.path)
	}
	if err != nil {
		_ = os.Remove(lock)
		return fmt.Errorf("write the index: %w", err)
	}
	return nil
}

// skipAllChecks asks this repo's run name to commit without its remaining
// checks. Like every skip it is the person's call: an agent's shell is refused.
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
	say(out, "[commit-queue] %s commits without its remaining checks\n", name)
	return 0
}
