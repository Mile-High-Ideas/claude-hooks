package main

import (
	"io"
	"slices"
	"strings"
	"time"

	"github.com/milehighideas/claude-hooks/internal/commitqueue"
	"github.com/milehighideas/claude-hooks/internal/queuedash"
)

// askE2E asks this repo's queued run to run e2e suites, by their config's names,
// or with --undo takes that back. Anyone may, agents included: it only adds
// checks.
func askE2E(args []string, out, errOut io.Writer) int {
	undo := slices.Contains(args, "--undo")
	args = slices.DeleteFunc(slices.Clone(args), func(arg string) bool { return arg == "--undo" })
	if len(args) < 2 || slices.ContainsFunc(args, func(arg string) bool { return strings.HasPrefix(arg, "-") }) {
		say(errOut, "%s", usage)
		return 2
	}
	name, suites := args[0], commitqueue.SplitSkip(strings.Join(args[1:], ","))
	q, _, repo, err := openQueue(".", 0)
	if err != nil {
		say(errOut, "%v\n", err)
		return 1
	}
	ref := commitqueue.RunRef{Name: name, Repo: repo.CommonDir}
	if undo {
		if err := q.UnaskE2E(ref, suites...); err != nil {
			say(errOut, "%v\n", err)
			return 1
		}
		say(out, "[commit-queue] %s no longer has to run: %s\n", name, strings.Join(suites, ", "))
		return 0
	}
	if err := queuedash.NewCollector(q, nil, nil).AskE2E(ref, time.Now(), suites...); err != nil {
		say(errOut, "commit-queue: %v\n", err)
		return 1
	}
	say(out, "[commit-queue] %s will run: %s\n", name, strings.Join(suites, ", "))
	return 0
}
