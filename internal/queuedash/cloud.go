package queuedash

import (
	"regexp"
	"slices"
	"strings"
	"time"
)

// CloudLabel is the label of a run that a cloud session made.
const CloudLabel = "Cloud"

// CloudReport is what a cloud session's runner sends to the inbox about its
// run: the run as that session's own dashboard would show it, and the end of
// its log.
type CloudReport struct {
	// Session names the cloud session, by the id its environment gives.
	Session string `json:"session"`
	// SentAt orders the reports of one run (Unix ms, the session's clock).
	SentAt int64       `json:"sentAt"`
	Run    RunningView `json:"run"`
	Log    string      `json:"log"`
}

// CloudRun is a cloud session's run as the page shows it. The page can only
// look at it: nothing here reaches the session.
type CloudRun struct {
	ID string `json:"id"`
	// SessionURL opens the session, when its id is one claude.ai knows.
	SessionURL string `json:"sessionUrl,omitempty"`
	// Lost is true for an unfinished run whose session has stopped reporting.
	Lost bool `json:"lost,omitempty"`
	// AsOf is what time the run's elapsed times are measured to: now, or the
	// last report of a run that no longer reports.
	AsOf int64       `json:"asOf"`
	Run  RunningView `json:"run"`
}

// CloudView is the page's Cloud section.
type CloudView struct {
	Runs []CloudRun `json:"runs"`
	// Problem says why the inbox cannot be read; Runs is then what it last said.
	Problem string `json:"problem,omitempty"`
}

// CloudSource gives the dashboard what the inbox holds. View returns nil when
// this machine has no inbox.
type CloudSource interface {
	View(now time.Time) *CloudView
	Log(id string) (string, bool)
}

// SetCloud makes the dashboard show the runs of source.
func (d *Dashboard) SetCloud(source CloudSource) { d.cloud = source }

// ReportOf is the view of one run for a CloudReport. It reports false until
// the run's log says when it was queued.
func (c *Collector) ReportOf(repoKey, name string, now time.Time) (RunningView, bool) {
	snap, err := c.queue.Snapshot()
	if err != nil {
		return RunningView{}, false
	}
	key := repoKey + "/" + name
	held := slices.ContainsFunc(queueSlots(snap), func(s QueueSlot) bool {
		return s.RepoKey+"/"+s.Owner == key
	})
	run, ok := c.readRun(c.runsDir(repoKey), repoKey, name, now, map[string]bool{key: held})
	if !ok || run.QueuedAt == nil {
		return RunningView{}, false
	}
	history := c.history.RecentSlotRuns(RecentLimit)
	view := runningView(run, now.UnixMilli(), history, &typicalCache{history: history, byMode: map[TestMode]map[string]*float64{}})
	return view, true
}

// InCloud marks view as a run of a cloud session. Its paths and its report
// folder are the session's, so the page must not look for them here.
func InCloud(view RunningView, session string) RunningView {
	if !view.Where.IsRemote() {
		view.Where = &Where{Location: LocationRemote, Runner: session, Label: CloudLabel, Reason: "ran in a cloud session"}
	}
	view.ReportDir, view.Worktree = nil, nil
	view.Steps = slices.Clone(view.Steps)
	for i := range view.Steps {
		view.Steps[i].Where = nil
	}
	view.Pending = slices.Clone(view.Pending)
	for i := range view.Pending {
		view.Pending[i].Where = nil
	}
	return view
}

// AsOf measures the elapsed times of an unfinished view to at.
func (v RunningView) AsOf(at int64) RunningView {
	if v.State == StateFinished {
		return v
	}
	since := func(start *int64) *int64 {
		if start == nil {
			return nil
		}
		ms := max(0, at-*start)
		return &ms
	}
	v.ElapsedMs = since(v.SlotAcquiredAt)
	v.Steps = slices.Clone(v.Steps)
	for i, step := range v.Steps {
		if step.Result == StepRunning {
			v.Steps[i].ElapsedMs = since(step.StartedAt)
		}
	}
	return v
}

var claudeSession = regexp.MustCompile(`^(?:cse|session)_[A-Za-z0-9]+$`)

// SessionURL is the page of a Claude cloud session, or "" for another id.
func SessionURL(session string) string {
	if !claudeSession.MatchString(session) {
		return ""
	}
	_, id, _ := strings.Cut(session, "_")
	return "https://claude.ai/code/session_" + id
}
