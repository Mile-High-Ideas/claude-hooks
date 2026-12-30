package queuedash

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/milehighideas/claude-hooks/internal/commitqueue"
)

// Collector reads the queue's state directory and keeps the history up to
// date:
//
//	<state>/slots, <state>/tickets     the queue (via commitqueue)
//	<state>/runs/<repo>/<name>.log     output so far
//	<state>/runs/<repo>/<name>.exit    exit code, written last
//	<state>/runs/<repo>/<name>.where.json  where the checks ran, if known
//
// Logs that have not changed since the last scan are not read again.
type Collector struct {
	queue   *commitqueue.Queue
	history *History
	alive   func(pid int) bool
	// finished caches runs whose log and exit file were unchanged, by path.
	finished map[string]cachedRun
	// staged caches what each running run is committing, by run ID.
	staged map[string]stagedFiles
	// defaults caches what each repository's default branch calls its suites.
	defaults map[string]cachedSuites
	// stored remembers which finished runs this process already wrote.
	stored map[string]bool
}

type cachedRun struct {
	key string
	run Run
}

// Scan is one look at the queue.
type Scan struct {
	Runs    []Run
	Slots   []QueueSlot
	Tickets []QueueTicket
	// Ingested counts runs the history did not hold before this scan.
	Ingested int
}

// NewCollector reads q's state and stores finished runs in history.
// alive reports whether a runner process still exists; nil uses the real
// process table.
func NewCollector(q *commitqueue.Queue, history *History, alive func(pid int) bool) *Collector {
	if alive == nil {
		alive = commitqueue.ProcessAlive
	}
	return &Collector{
		queue:    q,
		history:  history,
		alive:    alive,
		finished: map[string]cachedRun{},
		staged:   map[string]stagedFiles{},
		defaults: map[string]cachedSuites{},
		stored:   map[string]bool{},
	}
}

// Collect scans the queue and stores runs that finished. The first scan of
// a process stores every finished log on disk, which backfills a new
// history; later scans store only runs that just finished.
func (c *Collector) Collect(now time.Time) (Scan, error) {
	snap, err := c.queue.Snapshot()
	if err != nil {
		return Scan{}, fmt.Errorf("read queue: %w", err)
	}
	scan := Scan{Slots: queueSlots(snap), Tickets: queueTickets(snap)}
	holders := map[string]bool{}
	for _, s := range scan.Slots {
		holders[s.RepoKey+"/"+s.Owner] = true
	}
	scan.Runs, err = c.readRuns(now, holders)
	if err != nil {
		return Scan{}, err
	}
	for _, run := range scan.Runs {
		if run.State != StateFinished || c.stored[run.ID] {
			continue
		}
		isNew, err := c.history.Upsert(run)
		if err != nil {
			return Scan{}, err
		}
		if isNew {
			scan.Ingested++
		}
		c.stored[run.ID] = true
	}
	return scan, nil
}

func (c *Collector) readRuns(now time.Time, holders map[string]bool) ([]Run, error) {
	repoDirs, err := os.ReadDir(filepath.Join(c.queue.Dir(), "runs"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("list run directories: %w", err)
	}
	var runs []Run
	for _, d := range repoDirs {
		if !d.IsDir() {
			continue
		}
		dir := filepath.Join(c.queue.Dir(), "runs", d.Name())
		names, err := logNames(dir)
		if err != nil {
			return nil, err
		}
		for _, name := range names {
			if run, ok := c.readRun(dir, d.Name(), name, now, holders); ok {
				runs = append(runs, run)
			}
		}
	}
	return runs, nil
}

// runsDir is the folder of a repository's run logs.
func (c *Collector) runsDir(repoKey string) string {
	return filepath.Join(c.queue.Dir(), "runs", repoKey)
}

func logNames(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("list %s: %w", dir, err)
	}
	var names []string
	for _, e := range entries {
		n := e.Name()
		if !e.IsDir() && strings.HasSuffix(n, ".log") && !strings.HasPrefix(n, ".") {
			names = append(names, strings.TrimSuffix(n, ".log"))
		}
	}
	return names, nil
}

// readRun builds one run, from cache when its files have not changed.
func (c *Collector) readRun(dir, repoKey, name string, now time.Time, holders map[string]bool) (Run, bool) {
	logPath := filepath.Join(dir, name+".log")
	exitPath := filepath.Join(dir, name+".exit")
	logStat, err := os.Stat(logPath)
	if err != nil {
		return Run{}, false
	}
	exitStat, _ := os.Stat(exitPath)
	key := filesKey(logStat, exitStat)
	if cached, ok := c.finished[logPath]; ok && cached.key == key {
		return cached.run, true
	}
	text, exit, ok := readLogFiles(logPath, exitPath, exitStat)
	if !ok {
		return Run{}, false
	}
	run, ok := buildRunOrSkip(RunInput{
		Name:          name,
		RepoKey:       repoKey,
		Repo:          labelFromKey(repoKey),
		Text:          text,
		StepsText:     readStepsFile(StepsFile(dir, name)),
		LogMtimeMs:    logStat.ModTime().UnixMilli(),
		Exit:          exit,
		SlotHeld:      holders[repoKey+"/"+name],
		Where:         ReadWhere(WhereFile(dir, name)),
		NowMs:         now.UnixMilli(),
		IsRunnerAlive: c.alive,
	})
	if !ok {
		return Run{}, false
	}
	if exit != nil {
		c.nameSuites(&run, now)
		c.finished[logPath] = cachedRun{key: key, run: run}
		return run, true
	}
	if ctl, err := c.queue.ReadControlByKey(repoKey, name); err == nil {
		run.SkipRequested = ctl.Skip
		run.E2EAsked = ctl.WithE2E
		run.SkipChecksAsked = ctl.SkipChecks
		run.Target = ctl.Target
		run.PausedAt = ctl.PausedAt
		run.StopAskedAt = ctl.StopAt
		run.GoingBack = ctl.StopAt > 0 && ctl.RequeueAt > 0
	}
	if run.Worktree != nil {
		run.HasE2E = HasE2E(*run.Worktree)
		if run.State == StateRunning || run.State == StateWaiting {
			run.Plan = ReadStepPlan(*run.Worktree, c.stagedFor(run.ID, *run.Worktree), run.Where.IsRemote(), run.E2EAsked)
		}
	}
	c.nameSuites(&run, now)
	return run, true
}

// E2ERequestsOf says which e2e suites of the unfinished run name are skipped or
// asked to be, and which someone asked for; nil for none. held is whether it
// holds a slot.
func (c *Collector) E2ERequestsOf(repoKey, name string, held bool, now time.Time) (*E2ESkip, *E2EAsk) {
	run, ok := c.readRun(c.runsDir(repoKey), repoKey, name, now,
		map[string]bool{repoKey + "/" + name: held})
	if !ok || run.State == StateFinished {
		return nil, nil
	}
	return run.skipOf(), run.askOf()
}

// nameSuites finds the e2e suites that apply to run and what to call them. A
// step whose log has no label for it gets the one found.
func (c *Collector) nameSuites(run *Run, now time.Time) {
	if run.Worktree == nil {
		return
	}
	suites := c.suiteInfoFor(run.RepoKey, *run.Worktree, now)
	run.E2ESuites = e2eSuitesOf(*run, suites)
	run.OnDemand = onDemandOf(*run, suites)
	for _, suite := range run.E2ESuites {
		label := e2ePrefix + suite.Name
		if label == suite.Step {
			continue
		}
		if run.Plan != nil {
			run.Plan.labels[suite.Step] = label
		}
		for i := range run.Steps {
			if run.Steps[i].Name == suite.Step && run.Steps[i].Label == "" {
				run.Steps[i].Label = label
			}
		}
	}
}

// stagedFor is what run id is committing, read once per run: the index matches
// HEAD again when the commit lands, before the run's log ends.
func (c *Collector) stagedFor(id, worktree string) stagedFiles {
	if staged, ok := c.staged[id]; ok {
		return staged
	}
	staged, _ := readStagedFiles(worktree)
	c.staged[id] = staged
	return staged
}

// buildRunOrSkip builds a run, or reports false for a log BuildRun cannot
// read. A stamp the log pattern accepts but no clock shows, such as
// "25:61:00", makes BuildRun panic; one corrupt log must not take the whole
// dashboard down with it.
func buildRunOrSkip(in RunInput) (run Run, ok bool) {
	defer func() {
		if recover() != nil {
			run, ok = Run{}, false
		}
	}()
	return BuildRun(in), true
}

// readLogFiles reads a log and its exit code. `run` deletes both files and
// recreates the log when a name is queued again, so a reader can see an old
// exit file next to a new log. An exit file belongs to the log only if it
// was written no earlier than the log's last write (it is written last) and
// was not replaced while the log was read; otherwise the run counts as
// unfinished until a later scan.
func readLogFiles(logPath, exitPath string, exitStat fs.FileInfo) (string, *ExitInfo, bool) {
	data, err := os.ReadFile(logPath)
	if err != nil {
		return "", nil, false
	}
	code, codeErr := -1, errors.New("no exit file")
	if exitStat != nil {
		code, codeErr = readExitCode(exitPath)
	}
	logAfter, err := os.Stat(logPath)
	if err != nil {
		return "", nil, false
	}
	exitAfter, _ := os.Stat(exitPath)
	paired := exitStat != nil && exitAfter != nil && codeErr == nil &&
		os.SameFile(exitStat, exitAfter) && exitAfter.ModTime().Equal(exitStat.ModTime()) &&
		!exitStat.ModTime().Before(logAfter.ModTime())
	if !paired {
		return string(data), nil, true
	}
	return string(data), &ExitInfo{Code: code, MtimeMs: exitStat.ModTime().UnixMilli()}, true
}

func readExitCode(path string) (int, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(string(data)))
}

// filesKey identifies one version of a log and its exit file.
func filesKey(logStat, exitStat fs.FileInfo) string {
	key := fmt.Sprintf("%d:%d", logStat.ModTime().UnixNano(), logStat.Size())
	if exitStat != nil {
		key += fmt.Sprintf(":%d", exitStat.ModTime().UnixNano())
	}
	return key
}

// labelFromKey recovers the repo label from a commitqueue.RepoKey by
// dropping its hash suffix.
func labelFromKey(key string) string {
	if i := strings.LastIndex(key, "-"); i > 0 {
		return key[:i]
	}
	return key
}

func queueSlots(snap commitqueue.Snapshot) []QueueSlot {
	out := make([]QueueSlot, 0, len(snap.Held))
	for _, s := range snap.Held {
		out = append(out, QueueSlot{
			Slot:      s.Number,
			Owner:     s.Name,
			RepoKey:   commitqueue.RepoKey(s.Repo),
			Repo:      commitqueue.RepoLabel(s.Repo),
			StartedAt: s.StartedAt / int64(time.Millisecond),
			Worker:    s.Worker,

			CanSkipChecks: s.CanSkipChecks,
		})
	}
	return out
}

func queueTickets(snap commitqueue.Snapshot) []QueueTicket {
	out := make([]QueueTicket, 0, len(snap.Waiting))
	for _, t := range snap.Waiting {
		out = append(out, QueueTicket{
			ID:        t.ID,
			Name:      t.Name,
			RepoKey:   commitqueue.RepoKey(t.Repo),
			Repo:      commitqueue.RepoLabel(t.Repo),
			QueuedAt:  t.Arrived() / int64(time.Millisecond),
			Scheduled: t.Scheduled,

			CanSkipChecks: t.CanSkipChecks,
			HeldAt:        t.HeldAt,
		})
	}
	return out
}
