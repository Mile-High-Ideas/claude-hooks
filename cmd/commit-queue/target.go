package main

import (
	"errors"
	"io"

	"github.com/milehighideas/claude-hooks/internal/commitqueue"
	"github.com/milehighideas/claude-hooks/internal/workerpool"
)

// setRunTarget pins this repo's waiting run name to target: auto, local, or
// a worker in the workers file. Without a workers file only auto and local
// exist.
func setRunTarget(name, target string, out, errOut io.Writer) int {
	pool, err := workerpool.LoadPool(workerpool.DefaultPath())
	if err != nil && !errors.Is(err, workerpool.ErrNotConfigured) {
		say(errOut, "commit-queue: %v\n", err)
		return 1
	}
	if errors.Is(err, workerpool.ErrNotConfigured) {
		pool = workerpool.Pool{LocalLabel: workerpool.DefaultLocalLabel}
	}
	if !pool.HasTarget(target) {
		say(errOut, "commit-queue: unknown target %q; use auto, local or a worker from %s\n", target, workerpool.DefaultPath())
		return 2
	}
	q, _, repo, err := openQueue(".", 0)
	if err != nil {
		say(errOut, "%v\n", err)
		return 1
	}
	if err := q.SetTarget(commitqueue.RunRef{Name: name, Repo: repo.CommonDir}, target); err != nil {
		say(errOut, "%v\n", err)
		return 1
	}
	say(out, "[commit-queue] %s will run on %s\n", name, targetLabel(pool, target))
	return 0
}

// targetLabel is how target reads to a person.
func targetLabel(pool workerpool.Pool, target string) string {
	switch target {
	case "", commitqueue.TargetAuto:
		return "whichever target is free (auto)"
	case commitqueue.TargetLocal:
		return pool.LocalLabel + " (this machine)"
	}
	if w, ok := pool.Find(target); ok {
		return w.Label
	}
	return target
}
