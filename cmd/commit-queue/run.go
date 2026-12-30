package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/milehighideas/claude-hooks/internal/commitqueue"
	"github.com/milehighideas/claude-hooks/internal/proctree"
	"github.com/milehighideas/claude-hooks/internal/queuedash"
)

// The run log keeps the line formats of the shell queue it replaces
// (scripts/agent-commit/run-commit.sh in a consuming repo), so one
// parser reads old and new logs:
//
//	[run-commit] queued at <unix> pid <pid> on <branch> in <worktree>
//	[run-commit] subject: <first line of the message>
//	[commit-slot] <name> holds slot-<n> from HH:MM:SS
//	[commit-slot] <name> released slot-<n>

// runCommit queues a commit, runs `git commit <args>` in worktree once it
// holds a slot, and records the outcome as runs/<repo>/<name>.log and then
// <name>.exit. The exit file is written last, through a rename, so its
// presence means the log is complete. It returns git's exit code.
// runOptions are run's own flags, given before its name.
type runOptions struct {
	// SkipE2E asks the run to skip every e2e suite (EndToEndStep), as the
	// dashboard's Skip e2e toggle does.
	SkipE2E bool
	// Target pins the run from the start, as `commit-queue target` does for one
	// that waits: a run queued first and pinned after can start in between.
	Target string
	// WithE2E names e2e suites to run whatever the commit changes, as
	// `commit-queue with-e2e` does for a queued run.
	WithE2E []string
}

func runCommit(name, worktree string, gitArgs []string, slotsFlag int, opts runOptions) int {
	if err := validName(name); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	abs, err := filepath.Abs(worktree)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	q, cfg, repo, err := openQueue(abs, slotsFlag)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	dir := runsDir(q, repo)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	logPath := filepath.Join(dir, name+".log")
	exitPath := filepath.Join(dir, name+".exit")
	_ = os.Remove(exitPath)
	// A re-run of the name must not show where the last one ran.
	_ = os.Remove(queuedash.WhereFile(dir, name))
	stepsPath := queuedash.StepsFile(dir, name)
	_ = os.Remove(stepsPath)
	// The log has every step by the end of the run.
	defer func() { _ = os.Remove(stepsPath) }()
	logFile, err := os.Create(logPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer func() { _ = logFile.Close() }()

	shared := shareRun(q, repo, name, logPath, logFile)
	defer shared.finish()

	code := 1
	args, message, err := keepMessageFiles(gitArgs, abs, filepath.Join(dir, name+".msg"))
	if err != nil {
		say(logFile, "[run-commit] not queued: %v\n", err)
		fmt.Fprintf(os.Stderr, "commit-queue: %s was not queued: %v\n", name, err)
	} else {
		code = queueAndCommit(q, cfg, repo, name, abs, args, opts, logFile)
		message.remove()
	}
	shared.quiet()
	if err := writeExit(exitPath, code); err != nil {
		say(logFile, "[run-commit] could not write exit code: %v\n", err)
	}
	return code
}

// queueAndCommit does the work between opening the log and recording the
// exit code.
func queueAndCommit(q *commitqueue.Queue, cfg queueConfig, repo repoInfo, name, worktree string, gitArgs []string, opts runOptions, log io.Writer) int {
	branch, _ := gitOutput(worktree, "branch", "--show-current")
	if branch == "" {
		branch = "detached"
	}
	say(log, "[run-commit] queued at %d pid %d on %s in %s\n", time.Now().Unix(), os.Getpid(), branch, worktree)

	if header, ok := commitHeader(gitArgs); ok {
		say(log, "[run-commit] subject: %s\n", header)
		if cfg.MaxHeaderLength > 0 && len(header) > cfg.MaxHeaderLength {
			say(log, "[run-commit] commit header is %d characters; commitlint allows %d:\n[run-commit]   %s\n", len(header), cfg.MaxHeaderLength, header)
			return 1
		}
	}

	env, err := setupEnv(worktree, cfg.SetupScript, log)
	if err != nil {
		say(log, "[run-commit] %v\n", err)
		return 1
	}

	ref := commitqueue.RunRef{Name: name, Repo: repo.CommonDir}
	defer func() { _ = q.ClearControl(ref) }()
	// A control file left by an earlier run of this name that died is not
	// this run's: nothing can ask this run anything before it is queued.
	_ = q.ClearControl(ref)
	if opts.SkipE2E {
		if err := q.UpdateControl(ref, func(ctl *commitqueue.RunControl) {
			ctl.Skip = append(ctl.Skip, commitqueue.EndToEndStep)
		}); err != nil {
			say(log, "[run-commit] could not record --skip-e2e: %v\n", err)
			return 1
		}
	}
	if len(opts.WithE2E) > 0 {
		if err := q.UpdateControl(ref, func(ctl *commitqueue.RunControl) { ctl.WithE2E = opts.WithE2E }); err != nil {
			say(log, "[run-commit] could not record --with-e2e: %v\n", err)
			return 1
		}
	}
	if opts.Target != "" {
		if err := q.SetControlTarget(ref, opts.Target); err != nil {
			say(log, "[run-commit] could not record --target: %v\n", err)
			return 1
		}
	}
	// Mark the commit as this run's, for `commit-queue require` in its hooks,
	// hand the hooks the run's control file (steps to skip), and tell them
	// where to record where their checks run.
	env = append(env,
		runMarkerEnv+"="+name,
		ControlEnv+"="+q.ControlPath(ref),
		WhereFileEnv+"="+queuedash.WhereFile(runsDir(q, repo), name),
		StepsFileEnv+"="+queuedash.StepsFile(runsDir(q, repo), name),
	)

	// One subscription for the whole run, so a signal between attempts is
	// never left to the default action, which would skip the exit file.
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sigs)

	var back commitqueue.Requeued
	staged := &stagedIndex{worktree: worktree}
	drops := 0
	for {
		var code int
		code, back = commitAttempt(sigs, q, ref, worktree, gitArgs, env, log, back, !cfg.Targets, staged, &drops)
		if back.Position == 0 {
			return code
		}
		say(log, "[run-commit] requeued: back in line at #%d\n", back.Position)
		_ = os.Remove(queuedash.StepsFile(runsDir(q, repo), name))
		if back.Hold {
			say(log, "[run-commit] on hold: nothing else was waiting that could take its place; commit-queue resume %s lets it run\n", name)
		}
	}
}

// signalContext is cancelled by the next signal on sigs.
func signalContext(sigs <-chan os.Signal) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		select {
		case <-sigs:
			cancel()
		case <-ctx.Done():
		}
	}()
	return ctx, cancel
}

// ControlEnv names the variable that tells a run's hooks where its control
// file is, so pre-commit can read the steps to skip.
const ControlEnv = "COMMIT_QUEUE_CONTROL"

// WhereFileEnv names the variable that tells a run's hooks where to write
// the run's where file (queuedash.Where as JSON), so the dashboard and
// status can show where the checks ran.
const WhereFileEnv = "COMMIT_QUEUE_WHERE_FILE"

// StepsFileEnv names the variable that tells the run's pre-commit where to add
// its step lines as they happen, for the dashboard (queuedash.StepsFile).
const StepsFileEnv = "COMMIT_QUEUE_STEPS_FILE"

// commitAttempt waits for a slot, from the place in the line that back names
// when the run was requeued, runs the commit, and frees the slot. When a stop
// ended the commit and a requeue was asked for, it returns that, so the run
// goes back in line; otherwise the zero value and the exit code. So does a run
// whose worker cannot be reached before its checks start; drops counts the times
// that came after the worker had answered. A localOnly run never goes to a
// remote worker: its hook does not take a target.
func commitAttempt(sigs <-chan os.Signal, q *commitqueue.Queue, ref commitqueue.RunRef, worktree string, gitArgs, env []string, log io.Writer, back commitqueue.Requeued, localOnly bool, staged *stagedIndex, drops *int) (int, commitqueue.Requeued) {
	var done commitqueue.Requeued
	ctx, stop := signalContext(sigs)
	defer stop()
	caller := commitqueue.Caller{
		Name: ref.Name, Repo: ref.Repo, Scheduled: !localOnly, CanSkipChecks: true, Hold: back.Hold,
		OnResume: func() {
			say(log, "[run-commit] resumed at %s: no longer on hold\n", time.Now().Format("15:04:05"))
		},
		OnPin: func(p commitqueue.Pin) { sayPin(log, ref.Name, p) },
	}
	slot, err := q.Acquire(ctx, caller,
		func(position int) {
			if back.Position > 0 && back.Position != position {
				if err := q.Move(ref.Name, ref.Repo, back.Position); err == nil {
					position = back.Position
				}
			}
			say(log, "[commit-queue] %s waiting, position %d of the line\n", ref.Name, position)
			sayPinnedToDownWorker(q, ref, log)
		},
		func(r commitqueue.Reclaimed) { logReclaim(log, r) },
	)
	if errors.Is(err, commitqueue.ErrChecksSkipped) && ctx.Err() == nil {
		return commitWithoutChecks(ctx, q, ref, staged, gitArgs, env, log), done
	}
	if err != nil {
		say(log, "[commit-queue] %s gave up waiting: %v\n", ref.Name, err)
		sayWhoStopped(q, ref, log)
		return signalExitCode(ctx, 1), done
	}
	say(log, "[commit-slot] %s holds slot-%d from %s\n", ref.Name, slot.Number, time.Unix(0, slot.StartedAt).Format("15:04:05"))

	if slot.Remote() {
		say(log, "[commit-slot] %s handed slot-0 back; its checks run on %s\n", ref.Name, slot.Worker)
		if err := checkWorker(ctx, q, slot.Target); err != nil {
			freeSlot(q, ref, slot, log)
			if ctx.Err() != nil {
				return stoppedCode(ctx, q, ref, 1, log)
			}
			say(log, "[run-commit] %s does not answer, so no check started: %v\n", slot.Worker, err)
			return 1, commitqueue.Requeued{Position: 1}
		}
	}

	endLeftCommits(q, log)
	commitEnv := withTargetEnv(q, ref, slot, localOnly, withAskedEnv(q, ref, withSkipEnv(q, ref, worktree, env, log), log), log)
	started := func(pid int) func() { return recordCommit(q, ref, pid, log) }
	staged.save(log)
	commitCtx, endCommit := context.WithCancel(ctx)
	defer endCommit()
	var watch *lossWatch
	if slot.Remote() {
		watch = watchForLoss(commitCtx, log, endCommit)
	}
	code := gitCommit(commitCtx, worktree, gitArgs, commitEnv, started, log)
	loss := watch.end()

	freeSlot(q, ref, slot, log)
	if ctx.Err() == nil && code != 0 && loss != workerKept && !checksSkipAsked(q, ref) {
		if loss == lostBeforeChecks && *drops < maxDrops {
			*drops++
			say(log, "[run-commit] %s dropped out before any check started there\n", slot.Worker)
			return code, commitqueue.Requeued{Position: 1}
		}
		say(log, "[run-commit] lost connection to %s; nothing was committed, so queue the commit again\n", slot.Worker)
		return 1, done
	}
	if ctx.Err() == nil {
		if code != 0 && checksSkipAsked(q, ref) && staged.commitNotMade() {
			return commitWithoutChecks(ctx, q, ref, staged, gitArgs, env, log), done
		}
		return code, done
	}
	return stoppedCode(ctx, q, ref, code, log)
}

// stoppedCode is what an attempt that a stop ended returns: its code, and the
// trip back in line if a requeue asked for the stop.
func stoppedCode(ctx context.Context, q *commitqueue.Queue, ref commitqueue.RunRef, code int, log io.Writer) (int, commitqueue.Requeued) {
	code = signalExitCode(ctx, code)
	sayWhoStopped(q, ref, log)
	asked, err := q.TakeRequeue(ref)
	if err != nil {
		say(log, "[run-commit] could not read the requeue request: %v\n", err)
		return code, commitqueue.Requeued{}
	}
	return code, asked
}

// sayWhoStopped tells, in the run's log, from where and when its stop was asked.
// A signal from elsewhere, such as Ctrl-C, was not asked through the queue.
func sayWhoStopped(q *commitqueue.Queue, ref commitqueue.RunRef, log io.Writer) {
	ctl, err := q.ReadControl(ref)
	if err != nil || ctl.StopAt == 0 {
		return
	}
	say(log, "[run-commit] the stop was asked from %s at %s\n", ctl.StopBy, time.UnixMilli(ctl.StopAt).Format("15:04:05"))
}

// freeSlot frees the run's slot and says so.
func freeSlot(q *commitqueue.Queue, ref commitqueue.RunRef, slot commitqueue.Slot, log io.Writer) {
	if _, err := q.Release(ref.Name, ref.Repo); err != nil {
		say(log, "[commit-slot] %s could not release slot-%d: %v\n", ref.Name, slot.Number, err)
		return
	}
	say(log, "[commit-slot] %s released slot-%d\n", ref.Name, slot.Number)
}

// stopGrace is how long a stopped commit's processes get to exit after
// SIGTERM before they are killed. An end-to-end suite stops its servers in it.
var stopGrace = 20 * time.Second

// gitCommit runs git commit with the extra environment. When ctx ends (the
// runner got SIGINT or SIGTERM, as from `commit-queue stop`), it ends the
// commit, its hooks and its checks: the commit process may never pass a signal
// on to them. started is told the commit's process id, and what it returns is called
// when the commit is over.
func gitCommit(ctx context.Context, worktree string, args, env []string, started func(pid int) func(), log io.Writer) int {
	cmd := exec.Command("git", append([]string{"commit"}, args...)...)
	cmd.Dir = worktree
	cmd.Stdout = log
	cmd.Stderr = log
	cmd.Env = append(os.Environ(), env...)
	startInOwnProcessGroup(cmd)
	if err := cmd.Start(); err != nil {
		say(log, "[run-commit] start git commit: %v\n", err)
		return 1
	}
	defer started(cmd.Process.Pid)()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		return exitCode(err)
	case <-ctx.Done():
		say(log, "[run-commit] stopped: ending the commit and its checks\n")
		stopCommit(cmd, done, log)
		return signalExitCode(ctx, 130)
	}
}

// stopCommit ends the commit with every process under it, whatever process
// group or session they are in: SIGTERM, then SIGKILL to what is left after
// stopGrace. It waits for the commit to exit. The signal, not the commit,
// decides the run's exit code.
func stopCommit(cmd *exec.Cmd, done <-chan error, log io.Writer) {
	proctree.End([]int{cmd.Process.Pid}, stopGrace)
	// Anything started in the commit's group while it was ending.
	_ = killGroup(cmd)
	if err := <-done; err != nil {
		say(log, "[run-commit] the stopped commit ended with: %v\n", err)
	}
}

func exitCode(err error) int {
	if err == nil {
		return 0
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() >= 0 {
		return exit.ExitCode()
	}
	return 1
}

// signalExitCode is 130 when the run was interrupted, otherwise fallback.
func signalExitCode(ctx context.Context, fallback int) int {
	if ctx.Err() != nil {
		return 130
	}
	return fallback
}

func logReclaim(log io.Writer, r commitqueue.Reclaimed) {
	if r.Kind == "slot" {
		say(log, "[commit-slot] reclaimed stale slot-%d from %s (%s)\n", r.Slot, r.Name, r.Reason)
		return
	}
	say(log, "[commit-queue] dropped the ticket of %s (%s)\n", r.Name, r.Reason)
}

// writeExit writes the exit code through a temporary name, so a watcher
// never reads a half-written file.
func writeExit(path string, code int) error {
	tmp := filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+".tmp")
	if err := os.WriteFile(tmp, []byte(fmt.Sprintf("%d\n", code)), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// withSkipEnv adds SkipEnv to env when the run was asked to skip steps by
// the time its commit starts, and says so in the log. The hooks read later
// skips from the control file; SkipEnv is the list they can hand to checks
// on another machine, which cannot read that file.
func withSkipEnv(q *commitqueue.Queue, ref commitqueue.RunRef, worktree string, env []string, log io.Writer) []string {
	ctl, err := q.ReadControl(ref)
	if err != nil || len(ctl.Skip) == 0 {
		return env
	}
	say(log, "[run-commit] skipping on request: %s\n", strings.Join(ctl.Skip, ", "))
	if slices.Contains(ctl.Skip, commitqueue.EndToEndStep) {
		if queuedash.HasE2E(worktree) {
			say(log, "[run-commit] e2e skipped: no e2e pass is recorded for this commit's content\n")
		} else {
			say(log, "[run-commit] this repo's pre-commit has no e2e suites (features.e2e); there is no e2e to skip\n")
		}
	}
	return append(slices.Clone(env), commitqueue.SkipEnv+"="+commitqueue.JoinSkip(ctl.Skip))
}

// withAskedEnv adds WithE2EEnv to env when the run was asked for e2e suites by
// the time its commit starts, and says so in the log.
func withAskedEnv(q *commitqueue.Queue, ref commitqueue.RunRef, env []string, log io.Writer) []string {
	ctl, err := q.ReadControl(ref)
	if err != nil || len(ctl.WithE2E) == 0 {
		return env
	}
	say(log, "[run-commit] e2e asked for: %s\n", strings.Join(ctl.WithE2E, ", "))
	return append(slices.Clone(env), commitqueue.WithE2EEnv+"="+commitqueue.JoinSkip(ctl.WithE2E))
}

// runCommand parses run's own flags, which come before the name; git's
// flags follow the worktree and are not parsed here. --skip-e2e is the
// person's call, as a skip is: an agent's shell is refused. --target is
// anyone's: it only says where the checks run.
func runCommand(args []string, slotsFlag int, errOut io.Writer) int {
	var opts runOptions
	for len(args) > 0 && strings.HasPrefix(args[0], "--") {
		flag, value, hasValue := strings.Cut(args[0], "=")
		args = args[1:]
		switch {
		case flag == "--skip-e2e" && !hasValue:
			opts.SkipE2E = true
		case flag == "--with-e2e":
			if !hasValue && len(args) > 0 {
				value, args = args[0], args[1:]
			}
			if opts.WithE2E = commitqueue.SplitSkip(value); len(opts.WithE2E) == 0 {
				say(errOut, "commit-queue run --with-e2e needs the names of e2e suites, comma-separated\n")
				return 2
			}
		case flag == "--target":
			if !hasValue && len(args) > 0 {
				value, args = args[0], args[1:]
			}
			if code := checkTarget(value, errOut); code != 0 {
				return code
			}
			opts.Target = value
		default:
			say(errOut, "%s", usage)
			return 2
		}
	}
	if len(args) < 2 {
		say(errOut, "%s", usage)
		return 2
	}
	if opts.SkipE2E && isAgentShell() {
		say(errOut, "commit-queue run --skip-e2e refused: an agent may not skip a run's checks. Ask the person to skip e2e from their own terminal or the dashboard.\n")
		return 1
	}
	if opts.SkipE2E && len(opts.WithE2E) > 0 {
		say(errOut, "commit-queue run: --skip-e2e and --with-e2e contradict each other\n")
		return 2
	}
	if len(opts.WithE2E) > 0 {
		if err := queuedash.CheckSuites(args[1], opts.WithE2E); err != nil {
			say(errOut, "commit-queue: %v\n", err)
			return 2
		}
	}
	return runCommit(args[0], args[1], args[2:], slotsFlag, opts)
}

// withTargetEnv adds TargetEnv for the run's hook: where the queue sent it
// (this machine, or a worker for a remote hold), or where someone pinned it.
// A local-only run's queue placement is not passed on: its repository has
// not said its hook schedules by target, so the hook keeps choosing for
// itself, and only a person's pin reaches it. Without one it chooses.
func withTargetEnv(q *commitqueue.Queue, ref commitqueue.RunRef, slot commitqueue.Slot, localOnly bool, env []string, log io.Writer) []string {
	target := slot.Target
	if localOnly {
		target = ""
	}
	if target == "" {
		if ctl, err := q.ReadControl(ref); err == nil {
			target = ctl.Target
		}
	}
	if target == "" {
		return env
	}
	say(log, "[run-commit] target: %s\n", target)
	return append(slices.Clone(env), commitqueue.TargetEnv+"="+target)
}
