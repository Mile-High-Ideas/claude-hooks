// Package queuedash turns commit-queue state and run logs into the commit
// queue dashboard: runs with absolute step timings, bottleneck statistics,
// and the JSON the dashboard page polls.
//
// It is a port of a consuming repo's scripts/agent-commit/dashboard
// (JavaScript). JSON field names match that version, so the page reads
// either. Times are Unix milliseconds; nil marshals as JSON null.
package queuedash

import "github.com/milehighideas/claude-hooks/internal/workerpool"

// StepResult is how a step ended, or "running". StepEnded is a step that is
// neither passed nor failed: another check's failure ended it, or its log never
// said how it went and its group or its run ended first.
type StepResult string

// Step results, as the pre-commit runner's icons map onto them.
const (
	StepRunning StepResult = "running"
	StepPassed  StepResult = "passed"
	StepFailed  StepResult = "failed"
	StepWarning StepResult = "warning"
	StepSkipped StepResult = "skipped"
	StepEnded   StepResult = "ended"
)

// RunState is where a run is in its life.
type RunState string

// Run states.
const (
	StateWaiting   RunState = "waiting"
	StateRunning   RunState = "running"
	StateFinished  RunState = "finished"
	StateAbandoned RunState = "abandoned"
)

// TestMode is how a run's per-app test suites ran: one after another, or
// at the same time (claude-hooks testConfig.parallel).
type TestMode string

// Test modes.
const (
	TestModeSequential TestMode = "sequential"
	TestModeParallel   TestMode = "parallel"
)

// ParsedStep is one check as the log reports it, with clock stamps left as
// "HH:MM:SS" strings.
type ParsedStep struct {
	Name       string
	StartClock *string
	EndClock   *string
	DurationMs *int64
	Result     StepResult
	Note       *string
}

// SlotLine is the "[commit-slot] <name> holds slot-<n> from HH:MM:SS" line.
type SlotLine struct {
	Number int
	Clock  string
	// HandedTo is the worker a later "[commit-slot] <name> handed slot-<n>
	// back; its checks run on <label>" line names, once the run gave its
	// slot back to run on that worker.
	HandedTo string
}

// CommitLine is git's "[<branch> <sha>] <subject>" line.
type CommitLine struct {
	Branch  string
	SHA     string
	Subject string
}

// ParsedLog is everything a run log says, before times are resolved.
type ParsedLog struct {
	// WorkerLost says that the run ended because its worker's connection did,
	// such as "lost connection to Tower".
	WorkerLost string
	QueuedAtMs *int64
	PID        *int
	Branch     *string
	ReportSlug *string
	// ReportPath is the report folder the pre-commit run announced, as it
	// printed it: relative to the worktree, or absolute.
	ReportPath    *string
	Worktree      *string
	Subject       *string
	HeaderTooLong bool
	Slot          *SlotLine
	Released      bool
	// Requeues counts the times the run was sent back to the line.
	Requeues int
	// SkippedOnRequest lists the steps the run was asked to skip, from the
	// runner's "skipping on request" line and pre-commit's "skipped on
	// request" lines.
	SkippedOnRequest []string
	// ChecksSkipped is true for a commit made without any check, on request.
	ChecksSkipped bool
	// Reasons is why each suite runs, by step name.
	Reasons map[string]string
	// RuledOut are the suites the log says do not run, by step name.
	RuledOut map[string]bool
	// Labels is what to show for each suite that has a label, by step name.
	// The log's lines use the label; every step here goes by its name.
	Labels map[string]string
	// SlotHolders is who held the e2e slots when a suite last said that it
	// waits for one, by step name.
	SlotHolders map[string]string
	Steps       []ParsedStep
	Commit      *CommitLine
	LastLine    *string
}

// RunStep is one step of a run with absolute times.
type RunStep struct {
	Name string `json:"name"`
	// Label is what to show instead of Name, for a suite whose config gives
	// it one.
	Label      string     `json:"label,omitempty"`
	Seq        int        `json:"seq"`
	StartedAt  *int64     `json:"startedAt"`
	EndedAt    *int64     `json:"endedAt"`
	DurationMs *int64     `json:"durationMs"`
	Result     StepResult `json:"result"`
	Note       *string    `json:"note"`
	// Derived marks a stretch the runner does not stamp: setup before the
	// first check, and the rest of the hooks and git after the last.
	Derived bool `json:"derived"`
	// Where is where this check ran (Where.StepLocation); nil for derived
	// steps and for runs that have not started.
	Where *StepWhere `json:"where,omitempty"`
	// Reason is why the step ran, for a suite whose log says so: which of its
	// paths the commit changed.
	Reason string `json:"reason,omitempty"`
}

// Run is one queued commit.
type Run struct {
	ID string `json:"id"`
	// Name is the queue name the caller chose, unique within its repo.
	Name string `json:"name"`
	// RepoKey and Repo identify the repository (commitqueue.RepoKey and
	// RepoLabel). Empty for logs from the per-repo shell queue.
	RepoKey  string   `json:"repoKey"`
	Repo     string   `json:"repo"`
	State    RunState `json:"state"`
	Branch   *string  `json:"branch"`
	Worktree *string  `json:"worktree"`
	// ReportDir is the absolute path of the run's analysis-reports folder,
	// when the log names one the dashboard can place.
	ReportDir      *string `json:"reportDir"`
	Subject        *string `json:"subject"`
	SHA            *string `json:"sha"`
	QueuedAt       *int64  `json:"queuedAt"`
	Slot           *int    `json:"slot"`
	HandedTo       *string `json:"handedTo"` // the worker it handed its slot back to run on
	SlotAcquiredAt *int64  `json:"slotAcquiredAt"`
	FinishedAt     *int64  `json:"finishedAt"`
	ExitCode       *int    `json:"exitCode"`
	SlotWaitMs     *int64  `json:"slotWaitMs"`
	RunMs          *int64  `json:"runMs"`
	TotalMs        *int64  `json:"totalMs"`
	Failure        *string `json:"failure"`
	// Requeues counts the times the run was sent back to the line.
	Requeues int `json:"requeues"`
	// SkipRequested lists the steps someone asked this unfinished run to
	// skip (commit-queue skip, or the dashboard).
	SkipRequested []string `json:"skipRequested"`
	// SkipChecksAsked is true once someone asked this unfinished run to
	// commit without its remaining checks.
	SkipChecksAsked bool `json:"skipChecksAsked,omitempty"`
	// Target is the target someone pinned this unfinished run to: "local"
	// or a worker's name; empty for automatic.
	Target string `json:"target,omitempty"`
	// PausedAt is when someone paused this unfinished run (Unix ms; 0 when
	// it is not paused): commit-queue pause, or the dashboard.
	PausedAt int64 `json:"pausedAt,omitempty"`
	// StopAskedAt is when someone asked this unfinished run to stop (Unix ms),
	// 0 otherwise. GoingBack is whether it then goes back in line.
	StopAskedAt int64 `json:"stopAskedAt,omitempty"`
	GoingBack   bool  `json:"goingBack,omitempty"`
	// SkippedOnRequest lists the steps the run's log says were skipped
	// because someone asked (commit-queue skip, --skip-e2e, the dashboard).
	// Unlike SkipRequested it outlives the run, in the history.
	SkippedOnRequest []string `json:"skippedOnRequest,omitempty"`
	// ChecksSkipped is true for a run someone let commit without any of its
	// checks (commit-queue skip --all, or the dashboard).
	ChecksSkipped bool `json:"checksSkipped,omitempty"`
	// HasE2E is whether an unfinished run's pre-commit config has e2e suites
	// (features.e2e), the runs the Skip e2e toggle is for.
	HasE2E bool `json:"hasE2E,omitempty"`
	// E2ESuites are the e2e suites that apply to the run. A finished run keeps
	// them, so that what it skipped can still be told.
	E2ESuites []E2ESuite `json:"e2eSuites,omitempty"`
	// E2EAsked names the e2e suites someone asked this unfinished run to run.
	E2EAsked []string `json:"-"`
	// OnDemand are an unfinished run's e2e suites that run only when asked for.
	OnDemand []OnDemandSuite `json:"onDemand,omitempty"`
	// suitesInLog are the e2e suites its log says run.
	suitesInLog []string
	// Plan is what an unfinished run's own config says it will do; nil when
	// that cannot be read.
	Plan *StepPlan `json:"-"`
	// slotHolders is ParsedLog.SlotHolders, for the steps still to come.
	slotHolders map[string]string
	// ruledOut is ParsedLog.RuledOut.
	ruledOut map[string]bool
	// reasons is ParsedLog.Reasons.
	reasons map[string]string
	Steps   []RunStep `json:"steps"`
	// Where is where the run's checks ran (Tower or Local), from its
	// where file. A run that started without one is AssumedLocal; only a
	// run still waiting for its first slot has nil.
	Where *Where `json:"where"`
}

// ExitInfo is a run's exit file: its code and when it was written.
type ExitInfo struct {
	Code    int
	MtimeMs int64
}

// RunInput is everything BuildRun needs about one log.
type RunInput struct {
	Name    string
	RepoKey string
	Repo    string
	Text    string
	// StepsText is the run's steps file (StepsFile), read while it runs.
	StepsText string
	// LogBirthMs is when the log file was created, if the filesystem says.
	LogBirthMs *int64
	LogMtimeMs int64
	Exit       *ExitInfo
	// SlotHeld is whether the queue shows this run holding a slot now.
	SlotHeld bool
	// Where is the run's where file, if it has one. BuildRun defaults it
	// (ResolveWhere).
	Where         *Where
	NowMs         int64
	IsRunnerAlive func(pid int) bool
}

// Summary is a distribution of durations in milliseconds.
type Summary struct {
	Count int      `json:"count"`
	P50   *float64 `json:"p50"`
	P95   *float64 `json:"p95"`
	Max   *float64 `json:"max"`
}

// StepStat is the distribution of one step's duration across runs.
type StepStat struct {
	Name string `json:"name"`
	// Label is what to show instead of Name, as the newest run that has one
	// says (RunStep.Label).
	Label   string `json:"label,omitempty"`
	Derived bool   `json:"derived"`
	// Group is true for a step that contains others, such as "Tests"
	// around "Tests web".
	Group bool `json:"group"`
	Summary
}

// NamedDuration is a step name and how long it took.
type NamedDuration struct {
	Name       string `json:"name"`
	Label      string `json:"label,omitempty"`
	DurationMs int64  `json:"durationMs"`
}

// SlowRun is one row of the slowest-runs table.
type SlowRun struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Repo        string         `json:"repo"`
	Branch      *string        `json:"branch"`
	FinishedAt  *int64         `json:"finishedAt"`
	ExitCode    *int           `json:"exitCode"`
	RunMs       *int64         `json:"runMs"`
	SlotWaitMs  *int64         `json:"slotWaitMs"`
	SlowestStep *NamedDuration `json:"slowestStep"`
	// Where is where the run's checks ran.
	Where *Where `json:"where"`
}

// ModeStats is slot time and Tests time for passing runs of one test mode.
type ModeStats struct {
	Runs  int     `json:"runs"`
	Run   Summary `json:"run"`
	Tests Summary `json:"tests"`
}

// TestModeStats splits ModeStats by test mode.
type TestModeStats struct {
	Sequential ModeStats `json:"sequential"`
	Parallel   ModeStats `json:"parallel"`
}

// Bottlenecks is everything the bottleneck panel shows.
type Bottlenecks struct {
	Runs       int           `json:"runs"`
	Passed     int           `json:"passed"`
	Steps      []StepStat    `json:"steps"`
	SlotWait   Summary       `json:"slotWait"`
	Run        Summary       `json:"run"`
	Total      Summary       `json:"total"`
	ByTestMode TestModeStats `json:"byTestMode"`
	Slowest    []SlowRun     `json:"slowest"`
}

// LiveStep is a running run's step with elapsed and typical times.
type LiveStep struct {
	RunStep
	ElapsedMs *int64   `json:"elapsedMs"`
	TypicalMs *float64 `json:"typicalMs"`
	// Finishing is whether the step was asked to be skipped but runs to its
	// end, because it writes files.
	Finishing bool `json:"finishing,omitempty"`
}

// PendingStep is a step a running run has not started, by name.
type PendingStep struct {
	Name string `json:"name"`
	// Label is what to show instead of Name (RunStep.Label).
	Label     string   `json:"label,omitempty"`
	TypicalMs *float64 `json:"typicalMs"`
	// Where is where the step will run, by the run's where.
	Where *StepWhere `json:"where,omitempty"`
	// Reason is why a suite will run, from the run's own config and files.
	Reason string `json:"reason,omitempty"`
	// SlotHolders is who holds the e2e slots this suite waits for one of; empty
	// when it does not wait for one.
	SlotHolders string `json:"slotHolders,omitempty"`
}

// RunningView is a running or abandoned run as the page shows it.
type RunningView struct {
	Run
	// TestMode is only what this run's own suites have shown.
	TestMode  *TestMode     `json:"testMode"`
	ElapsedMs *int64        `json:"elapsedMs"`
	Steps     []LiveStep    `json:"steps"`
	Pending   []PendingStep `json:"pending"`
	// SkipReach is whether a skip or a pause asked now reaches its checks.
	SkipReach SkipReach `json:"skipReach"`
	E2ESkip   *E2ESkip  `json:"e2eSkip,omitempty"`
	// E2EAsk says which suites someone asked for.
	E2EAsk *E2EAsk `json:"e2eAsk,omitempty"`
	// SuiteGroups are the groups of suites the page has a skip button for.
	SuiteGroups []SuiteGroupAction `json:"suiteGroups,omitempty"`
}

// RecentView is a finished run with its test mode.
type RecentView struct {
	Run
	TestMode *TestMode `json:"testMode"`
	E2ESkip  *E2ESkip  `json:"e2eSkip,omitempty"`
	E2EAsk   *E2EAsk   `json:"e2eAsk,omitempty"`
}

// QueueSlot is one held slot, from the queue state.
type QueueSlot struct {
	Slot      int    `json:"slot"`
	Owner     string `json:"owner"`
	RepoKey   string `json:"repoKey"`
	Repo      string `json:"repo"`
	StartedAt int64  `json:"startedAt"`
	// Worker is the worker label of a run that handed its slot back
	// (slot 0); empty for one of this machine's slots.
	Worker string `json:"worker,omitempty"`
	// Where is set on a slot held without a run log (commit-queue
	// acquire): whatever holds it runs here.
	Where *Where `json:"where,omitempty"`
	// CanSkipChecks is whether the run can skip its remaining checks.
	CanSkipChecks bool `json:"canSkipChecks,omitempty"`
}

// QueueTicket is one waiter, from the queue state, in serving order.
type QueueTicket struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	RepoKey  string `json:"repoKey"`
	Repo     string `json:"repo"`
	QueuedAt int64  `json:"queuedAt"`
	// Scheduled is whether the queue may send the run to any target: its
	// repository's hook takes COMMIT_QUEUE_TARGET (commitQueue.targets).
	Scheduled bool `json:"scheduled,omitempty"`
	// CanSkipChecks is whether the run can still skip all its checks.
	CanSkipChecks bool `json:"canSkipChecks,omitempty"`
	// HeldAt is when the run went back in line on hold (Unix ms), or 0.
	HeldAt int64 `json:"heldAt,omitempty"`
}

// WaitingView is one waiter as the page shows it. Position 1 is next.
type WaitingView struct {
	Position int `json:"position"`
	// ID is the queue ticket's id, which a reorder names.
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	RepoKey  string  `json:"repoKey"`
	Repo     string  `json:"repo"`
	Branch   *string `json:"branch"`
	Subject  *string `json:"subject"`
	Worktree *string `json:"worktree"`
	// SkipRequested lists the steps someone asked the run to skip before
	// it starts (the dashboard's Skip e2e, commit-queue run --skip-e2e).
	SkipRequested []string `json:"skipRequested"`
	// Target is the target someone pinned the waiting run to: "local" or
	// a worker's name; empty for automatic.
	Target string `json:"target,omitempty"`
	// HasE2E is whether the run's pre-commit config has e2e suites.
	HasE2E bool `json:"hasE2E,omitempty"`
	// E2ESkip, E2EAsk, OnDemand and SuiteGroups are as in RunningView.
	E2ESkip     *E2ESkip           `json:"e2eSkip,omitempty"`
	E2EAsk      *E2EAsk            `json:"e2eAsk,omitempty"`
	OnDemand    []OnDemandSuite    `json:"onDemand,omitempty"`
	SuiteGroups []SuiteGroupAction `json:"suiteGroups,omitempty"`
	// Scheduled is whether the run can be sent to a target; the page offers
	// the target menu only then (or to clear a pin already set).
	Scheduled bool `json:"scheduled,omitempty"`
	// CanSkipChecks is whether the page offers Skip all checks.
	CanSkipChecks bool `json:"canSkipChecks,omitempty"`
	// HeldAt is when the run went back in line on hold (Unix ms); the page
	// says why and offers Resume.
	HeldAt int64 `json:"heldAt,omitempty"`
	// Where is where a requeued run's checks ran last time, if known.
	Where    *Where `json:"where"`
	QueuedAt int64  `json:"queuedAt"`
	WaitMs   int64  `json:"waitMs"`
}

// HistoryCounts is how much the history holds.
type HistoryCounts struct {
	Runs  int `json:"runs"`
	Steps int `json:"steps"`
}

// StateInput is everything BuildDashboardState needs.
type StateInput struct {
	// Runs is every run the run logs describe right now.
	Runs []Run
	// Slots and Tickets are the queue's state; Tickets in serving order.
	Slots   []QueueSlot
	Tickets []QueueTicket
	// Recent is the newest finished runs for the results list; WindowRuns
	// the newest runs that took a slot, which the statistics cover in full.
	Recent        []Run
	WindowRuns    []Run
	NowMs         int64
	SlotCount     int
	HistoryCounts HistoryCounts
}

// DashboardState is the JSON the page polls.
type DashboardState struct {
	GeneratedAt int64         `json:"generatedAt"`
	SlotCount   int           `json:"slotCount"`
	Slots       []QueueSlot   `json:"slots"`
	Running     []RunningView `json:"running"`
	// HeldWithoutRun is slots held by `commit-queue acquire`, which writes
	// no run log, so the page can still show who holds them.
	HeldWithoutRun []QueueSlot   `json:"heldWithoutRun"`
	Abandoned      []RunningView `json:"abandoned"`
	Waiting        []WaitingView `json:"waiting"`
	Recent         []RecentView  `json:"recent"`
	Bottlenecks    Bottlenecks   `json:"bottlenecks"`
	History        HistoryCounts `json:"history"`
	// Targets is where a waiting run can be sent (the workers file's
	// workers, this machine and Auto); empty without a workers file.
	Targets []workerpool.Target `json:"targets"`
	// Devices is each machine's slots in use, this machine first; empty
	// without a workers file, when the page counts this machine's slots.
	Devices []DeviceView `json:"devices"`
	// Version is what the server was built as.
	Version VersionView `json:"version"`
	// DefaultWindow is how many runs the statistics cover unless the page asks
	// otherwise (--window).
	DefaultWindow int `json:"defaultWindow"`
	// Cloud is the runs of cloud sessions; nil on a machine with no inbox.
	Cloud *CloudView `json:"cloud,omitempty"`
}
