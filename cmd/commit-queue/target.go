package main

import (
	"errors"
	"fmt"
	"io"

	"github.com/milehighideas/claude-hooks/internal/commitqueue"
	"github.com/milehighideas/claude-hooks/internal/workerpool"
)

// setRunTarget pins this repo's waiting run name to target: auto, local, or
// a worker in the workers file. Without a workers file only auto and local
// exist.
func setRunTarget(name, target string, out, errOut io.Writer) int {
	pool, code := poolWithTarget(target, errOut)
	if code != 0 {
		return code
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

// poolWithTarget loads the workers file and makes sure that target is one of its
// targets. It returns the exit code to end with, or 0.
func poolWithTarget(target string, errOut io.Writer) (workerpool.Pool, int) {
	pool, err := workerpool.LoadPool(workerpool.DefaultPath())
	if err != nil && !errors.Is(err, workerpool.ErrNotConfigured) {
		say(errOut, "commit-queue: %v\n", err)
		return pool, 1
	}
	if errors.Is(err, workerpool.ErrNotConfigured) {
		pool = workerpool.Pool{LocalLabel: workerpool.DefaultLocalLabel}
	}
	if target == "" || !pool.HasTarget(target) {
		say(errOut, "commit-queue: unknown target %q; use auto, local or a worker from %s\n", target, workerpool.DefaultPath())
		return pool, 2
	}
	return pool, 0
}

// checkTarget returns 0 when target is one that a run can be sent to.
func checkTarget(target string, errOut io.Writer) int {
	_, code := poolWithTarget(target, errOut)
	return code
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

// sayPin tells, in a waiting run's log, where its checks were asked to run
// instead, from where and when, or that its pin cannot be read.
func sayPin(log io.Writer, name string, p commitqueue.Pin) {
	if p.Err != nil {
		say(log, "[commit-queue] cannot read where %s was asked to run, so it waits until that works: %v\n", name, p.Err)
		return
	}
	pool, err := workerpool.LoadPool(workerpool.DefaultPath())
	if err != nil {
		pool = workerpool.Pool{LocalLabel: workerpool.DefaultLocalLabel}
	}
	asked := ""
	if p.By != "" {
		asked = fmt.Sprintf(", changed from %s at %s", p.By, p.At.Format("15:04:05"))
	}
	say(log, "[commit-queue] %s will run on %s%s\n", name, targetLabel(pool, p.Target), asked)
}
