package commitqueue

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// RunControl is what someone has asked of a run beyond its commit. It lives
// in <state>/control/<repo key>/<name>.json; the runner removes it when the
// run ends.
type RunControl struct {
	// RequeueAt, when above zero, makes the runner's next stop a trip back
	// to the line, to this position, instead of the end of the run.
	RequeueAt int `json:"requeueAt,omitempty"`
	// RequeueHeld makes that trip end on hold (Ticket.HeldAt).
	RequeueHeld bool `json:"requeueHeld,omitempty"`
	// Skip names steps the run's pre-commit check should skip.
	Skip []string `json:"skip,omitempty"`
	// WithE2E names the e2e suites, as their config does, that someone asked
	// this run to run (Queue.AskE2E).
	WithE2E []string `json:"withE2E,omitempty"`
	// StopAt, when above zero, is when someone asked the run to stop (Unix
	// milliseconds), and StopBy from where (Options.Source). With RequeueAt it
	// goes back in line instead of ending.
	StopAt int64  `json:"stopAt,omitempty"`
	StopBy string `json:"stopBy,omitempty"`
	// Target is where the run's checks should run: TargetLocal or a
	// remote worker's name. Empty leaves the choice to the hook.
	Target string `json:"target,omitempty"`
	// TargetBy and TargetAt say from where Target was last changed
	// (Options.Source), and when (Unix milliseconds).
	TargetBy string `json:"targetBy,omitempty"`
	TargetAt int64  `json:"targetAt,omitempty"`
	// PausedAt, when above zero, is when someone paused the run (Unix
	// milliseconds). Its pre-commit check freezes the processes of its
	// running steps and starts no new step until the run is resumed.
	PausedAt int64 `json:"pausedAt,omitempty"`
	// SkipChecks lets the commit through without its remaining checks
	// (Queue.SkipChecks).
	SkipChecks bool `json:"skipChecks,omitempty"`
	// EndSuites, when set, ends the run's e2e suites early and says why, such
	// as "Typecheck failed": a check on the run's worker failed, so the
	// commit is blocked whatever the suites on this machine find (EndSuites).
	EndSuites string `json:"endSuites,omitempty"`
}

// EndingSuitesPrefix starts the line pre-commit prints when a failed check ends
// the run's e2e suites; the reason follows.
const EndingSuitesPrefix = "  ⏹ ending the end-to-end tests: "

// EndSuites asks the run with the control file path, as its runner handed it to
// the hook, to end its e2e suites for reason. The first reason stays.
func EndSuites(path, reason string) error {
	// <state>/control/<repo key>/<name>.json
	q, err := New(Options{Dir: filepath.Dir(filepath.Dir(filepath.Dir(path)))})
	if err != nil {
		return err
	}
	return q.withLock(func() error {
		return changeControl(path, func(ctl *RunControl) {
			if ctl.EndSuites == "" {
				ctl.EndSuites = reason
			}
		})
	})
}

// Paused reports whether the run was asked to pause.
func (c RunControl) Paused() bool { return c.PausedAt > 0 }

// RunRef names a run: its name within a repository.
type RunRef struct {
	Name string
	Repo string
}

// ControlPath is where ref's control file lives.
func (q *Queue) ControlPath(ref RunRef) string {
	return filepath.Join(q.dir, "control", RepoKey(ref.Repo), FileSafe(ref.Name)+".json")
}

// ReadControl returns ref's control, or the zero value when there is none.
func (q *Queue) ReadControl(ref RunRef) (RunControl, error) {
	return readControl(q.ControlPath(ref))
}

// ReadControlFile reads a control file by path, as a run's hook does through
// the path its runner hands it. A missing file is the zero value.
func ReadControlFile(path string) (RunControl, error) {
	return readControl(path)
}

func readControl(path string) (RunControl, error) {
	var ctl RunControl
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return ctl, nil
	}
	if err != nil {
		return ctl, fmt.Errorf("commitqueue: read control: %w", err)
	}
	if err := json.Unmarshal(data, &ctl); err != nil {
		return ctl, fmt.Errorf("commitqueue: decode control %s: %w", filepath.Base(path), err)
	}
	return ctl, nil
}

// UpdateControl changes ref's control under the queue lock.
func (q *Queue) UpdateControl(ref RunRef, change func(*RunControl)) error {
	return q.withLock(func() error { return q.updateControlLocked(ref, change) })
}

// updateControlLocked is UpdateControl for a caller that holds the lock.
func (q *Queue) updateControlLocked(ref RunRef, change func(*RunControl)) error {
	return changeControl(q.ControlPath(ref), change)
}

// changeControl applies change to the control file path. The caller holds the
// lock.
func changeControl(path string, change func(*RunControl)) error {
	ctl, err := readControl(path)
	if err != nil {
		return err
	}
	change(&ctl)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("commitqueue: create control dir: %w", err)
	}
	return replaceJSON(path, ctl)
}

// ClearControl removes ref's control file, as its runner does when the run
// ends, so the next run of that name starts clean.
func (q *Queue) ClearControl(ref RunRef) error {
	return removeIfExists(q.ControlPath(ref))
}

// Requeued is the trip back to the line that a requeue asked for.
type Requeued struct {
	// Position is where in the line, or 0 when no requeue was asked.
	Position int
	// Hold is whether the run waits there until Resume.
	Hold bool
}

// TakeRequeue returns what a requeue asked for, and clears it.
func (q *Queue) TakeRequeue(ref RunRef) (Requeued, error) {
	var asked Requeued
	err := q.UpdateControl(ref, func(ctl *RunControl) {
		asked = Requeued{Position: ctl.RequeueAt, Hold: ctl.RequeueHeld}
		ctl.RequeueAt, ctl.RequeueHeld = 0, false
		ctl.StopAt, ctl.StopBy = 0, ""
		// It was about the attempt that ends here.
		ctl.EndSuites = ""
	})
	return asked, err
}

// Requeue sends a running run back to the line at position: its commit is
// aborted and its slot freed, as by Stop, and its runner then waits again
// from that place and reruns the commit when served. Only a run that holds a
// slot can be requeued. When no other waiter could use what it gives up, it
// would be served again at once and only lose its progress, so it goes back on
// hold instead (Stopped.OnHold) until Resume.
func (q *Queue) Requeue(ref RunRef, position int) (Stopped, error) {
	if position < 1 {
		return Stopped{}, fmt.Errorf("commitqueue: position must be 1 or more, got %d", position)
	}
	target, err := q.stopTarget(ref.Name, ref.Repo)
	if err != nil {
		return Stopped{}, err
	}
	if !target.Held {
		return Stopped{}, fmt.Errorf("%w: %s is waiting, not running; move it instead", ErrNotRunning, ref.Name)
	}
	hold := false
	err = q.withLock(func() error {
		taker, err := q.someoneCanReplace(ref)
		if err != nil {
			return err
		}
		hold = !taker
		return q.updateControlLocked(ref, func(ctl *RunControl) {
			ctl.RequeueAt, ctl.RequeueHeld = position, hold
		})
	})
	if err != nil {
		return Stopped{}, err
	}
	stopped, err := q.Stop(ref.Name, ref.Repo)
	if err != nil {
		_, _ = q.TakeRequeue(ref)
	}
	stopped.OnHold = hold
	return stopped, err
}

// ErrNotRunning: a requeue or swap named a run that holds no slot.
var ErrNotRunning = errors.New("commitqueue: run holds no slot")

// Swap gives running's slot to waiting: waiting moves to the front of the
// line and running goes back in behind it, so waiting is served by the slot
// running frees.
// Nothing moves unless running is a runner that can be requeued.
func (q *Queue) Swap(running, waiting RunRef) error {
	target, err := q.stopTarget(running.Name, running.Repo)
	if err != nil {
		return err
	}
	if !target.Held {
		return fmt.Errorf("%w: %s is waiting, not running", ErrNotRunning, running.Name)
	}
	if !isCommitQueueProcess(target.PID) {
		return ErrNotARunner
	}
	if err := q.Move(waiting.Name, waiting.Repo, 1); err != nil {
		return err
	}
	_, err = q.Requeue(running, 2)
	return err
}

// Skip asks a queued run, waiting or running, to skip these steps. A group
// name ("Tests") skips every step under it ("Tests web"). Steps not yet
// started never start; a running test suite or e2e suite is ended.
func (q *Queue) Skip(ref RunRef, steps ...string) error {
	if _, err := q.stopTarget(ref.Name, ref.Repo); err != nil {
		return err
	}
	return q.UpdateControl(ref, func(ctl *RunControl) {
		for _, step := range steps {
			if step != "" && !slices.Contains(ctl.Skip, step) {
				ctl.Skip = append(ctl.Skip, step)
			}
		}
	})
}

// Pause asks a running run to pause: its checks freeze where they are and
// it keeps its slot, so the machine's CPUs go to the other runs and nothing
// new starts in its place. Pausing a paused run keeps its first pause time.
// A run still waiting in line has nothing to freeze; move it instead.
func (q *Queue) Pause(ref RunRef) error {
	target, err := q.stopTarget(ref.Name, ref.Repo)
	if err != nil {
		return err
	}
	if !target.Held {
		return fmt.Errorf("%w: %s is waiting, not running; move it instead", ErrNotRunning, ref.Name)
	}
	at := q.now().UnixMilli()
	return q.UpdateControl(ref, func(ctl *RunControl) {
		if ctl.PausedAt == 0 {
			ctl.PausedAt = at
		}
	})
}

// Resume lets a paused run go on from where it was frozen, and a run on hold
// in the line take its turn. Resuming any other run changes nothing.
func (q *Queue) Resume(ref RunRef) error {
	if _, err := q.stopTarget(ref.Name, ref.Repo); err != nil {
		return err
	}
	return q.withLock(func() error {
		if err := q.releaseHold(ref); err != nil {
			return err
		}
		return q.updateControlLocked(ref, func(ctl *RunControl) { ctl.PausedAt = 0 })
	})
}

// ReadControlByKey reads the control of the run name in the repository with
// this RepoKey, as the dashboard knows runs. Missing is the zero value.
func (q *Queue) ReadControlByKey(repoKey, name string) (RunControl, error) {
	return readControl(filepath.Join(q.dir, "control", repoKey, FileSafe(name)+".json"))
}

// Unskip takes steps back off a queued run's skip list, for a skip asked of
// a run that has not started yet. A step already skipped stays skipped.
func (q *Queue) Unskip(ref RunRef, steps ...string) error {
	if _, err := q.stopTarget(ref.Name, ref.Repo); err != nil {
		return err
	}
	return q.UpdateControl(ref, func(ctl *RunControl) {
		ctl.Skip = slices.DeleteFunc(ctl.Skip, func(step string) bool {
			return slices.Contains(steps, step)
		})
	})
}

// EndToEndStep is the step group of every e2e suite ("End-to-end tests
// portal"), the name a skip of all e2e uses.
const EndToEndStep = "End-to-end tests"

// SkipEnv names the variable a runner sets, when its commit starts, to the
// steps the run was asked to skip, comma-separated. The control file
// (ControlEnv) is only readable on this machine; this variable is what a
// hook forwards to the checks it runs elsewhere, such as a remote runner.
const SkipEnv = "COMMIT_QUEUE_SKIP"

// JoinSkip encodes steps for SkipEnv. Step names never hold a comma.
func JoinSkip(steps []string) string {
	return strings.Join(steps, ",")
}

// SplitSkip decodes SkipEnv's value, dropping empty names.
func SplitSkip(value string) []string {
	var steps []string
	for _, step := range strings.Split(value, ",") {
		if step = strings.TrimSpace(step); step != "" {
			steps = append(steps, step)
		}
	}
	return steps
}
