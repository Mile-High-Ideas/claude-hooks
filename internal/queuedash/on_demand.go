package queuedash

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/milehighideas/claude-hooks/internal/commitqueue"
)

// askedReason is why pre-commit's log says a suite runs that someone asked for.
const askedReason = "a request"

// OnDemandState is what can still be done about an on-demand suite of a run.
type OnDemandState string

// States of an on-demand suite.
const (
	// OnDemandOffered: it does not run, and can be asked for.
	OnDemandOffered OnDemandState = "offered"
	// OnDemandAsked: it was asked for and has not started.
	OnDemandAsked OnDemandState = "asked"
	// OnDemandStarted: it was asked for, and runs or has ended.
	OnDemandStarted OnDemandState = "started"
	// OnDemandClosed: the run takes no more requests, and it was not asked for
	// in time.
	OnDemandClosed OnDemandState = "closed"
)

// OnDemandSuite is an e2e suite that runs only when someone asks for it
// (e2eConfig.suites[].onDemand).
type OnDemandSuite struct {
	// Suite is its name in the config, which a request gives.
	Suite string `json:"suite"`
	// Step, Name and Group are as in E2ESuite.
	Step  string        `json:"step"`
	Name  string        `json:"name"`
	Group string        `json:"group,omitempty"`
	State OnDemandState `json:"state"`
	// TooLate is true for one that was asked for after the run had closed.
	TooLate bool `json:"tooLate,omitempty"`
}

// E2EAsk says which e2e suites of a run someone asked for.
type E2EAsk struct {
	// Text is "iOS e2e asked for", or "mobile e2e asked for" for a whole group.
	Text   string   `json:"text"`
	Suites []string `json:"suites"`
}

// onDemandOf lists the on-demand suites of an unfinished run, in config order.
func onDemandOf(run Run, suites suiteInfo) []OnDemandSuite {
	if run.Plan == nil {
		return nil
	}
	var out []OnDemandSuite
	for _, name := range run.Plan.onDemand {
		info := suites.suite(e2ePrefix + name)
		out = append(out, OnDemandSuite{
			Suite: name, Step: info.Step, Name: info.Name, Group: info.Group,
			State:   run.onDemandState(name),
			TooLate: run.ruledOut[info.Step] && slices.Contains(run.E2EAsked, name),
		})
	}
	return out
}

func (r Run) onDemandState(name string) OnDemandState {
	step := e2ePrefix + name
	started := slices.ContainsFunc(r.Steps, func(s RunStep) bool { return s.Name == step })
	switch {
	case started:
		return OnDemandStarted
	case r.ruledOut[step]:
		return OnDemandClosed
	case slices.Contains(r.E2EAsked, name) || r.reasons[step] == askedReason:
		return OnDemandAsked
	}
	return OnDemandOffered
}

// askOf says which suites someone asked run for, or nil for none. A finished run
// goes by its log, which says why each suite ran.
func (r Run) askOf() *E2EAsk {
	var asked []E2ESuite
	for _, suite := range r.E2ESuites {
		name := strings.TrimPrefix(suite.Step, e2ePrefix)
		if r.reasons[suite.Step] == askedReason || slices.Contains(r.E2EAsked, name) {
			asked = append(asked, suite)
		}
	}
	if len(asked) == 0 {
		return nil
	}
	ask := &E2EAsk{Text: joinNames(groupNames(r.E2ESuites, asked)) + " e2e asked for"}
	for _, suite := range asked {
		ask.Suites = append(ask.Suites, suite.Name)
	}
	return ask
}

// ErrTooLateForE2E: the run takes no more requests for the suite.
var ErrTooLateForE2E = errors.New("too late")

// ErrUnknownSuite: the run's config has no such e2e suite.
var ErrUnknownSuite = errors.New("unknown e2e suite")

// CheckSuites returns an ErrUnknownSuite when the config in worktree lacks one
// of the e2e suites names, or has none turned on.
func CheckSuites(worktree string, names []string) error {
	config, err := readPlanConfig(worktree)
	if err != nil || !config.Features["e2e"] {
		return fmt.Errorf("%w: %s has no e2e suites (features.e2e in .pre-commit.json)", ErrUnknownSuite, worktree)
	}
	var known []string
	for _, suite := range config.E2E.Suites {
		known = append(known, suite.Name)
	}
	for _, name := range names {
		if !slices.Contains(known, name) {
			return fmt.Errorf("%w %q; this commit has %s", ErrUnknownSuite, name, strings.Join(known, ", "))
		}
	}
	return nil
}

// AskE2E asks the queued run ref to run suites (Queue.AskE2E), or says why it
// cannot: one is not in its config, or the run is too far along.
func (c *Collector) AskE2E(ref commitqueue.RunRef, now time.Time, suites ...string) error {
	snap, err := c.queue.Snapshot()
	if err != nil {
		return err
	}
	held := slices.ContainsFunc(snap.Held, func(s commitqueue.Slot) bool { return s.Name == ref.Name && s.Repo == ref.Repo })
	if err := c.checkAsk(commitqueue.RepoKey(ref.Repo), ref.Name, held, suites, now); err != nil {
		return err
	}
	return c.queue.AskE2E(ref, suites...)
}

func (c *Collector) checkAsk(repoKey, name string, held bool, suites []string, now time.Time) error {
	run, ok := c.readRun(filepath.Join(c.queue.Dir(), "runs", repoKey), repoKey, name, now,
		map[string]bool{repoKey + "/" + name: held})
	if !ok || run.State == StateFinished || run.Worktree == nil {
		return fmt.Errorf("%w: %s", commitqueue.ErrNotQueued, name)
	}
	if err := CheckSuites(*run.Worktree, suites); err != nil {
		return err
	}
	for _, suite := range suites {
		switch run.onDemandState(suite) {
		case OnDemandStarted:
			return fmt.Errorf("%w: %s runs this suite already, or did: %s", ErrTooLateForE2E, name, suite)
		case OnDemandClosed:
			return fmt.Errorf("%w: the end-to-end tests of %s are over for %s. Put it back in line (commit-queue requeue %s) and ask while it waits", ErrTooLateForE2E, name, suite, name)
		}
	}
	return nil
}
