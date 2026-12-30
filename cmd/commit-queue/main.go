// Command commit-queue limits how many pre-commit suites run on a machine
// at once and serves waiting commits first come, first served, unless
// someone reorders the line (move, bump, or the dashboard).
//
//	commit-queue run <name> <worktree> <git commit args...>
//	commit-queue acquire <name> [--pid <owner>]
//	commit-queue release <name>
//	commit-queue move <name> <position>
//	commit-queue bump <name>
//	commit-queue stop <name>
//	commit-queue requeue <name> [position]
//	commit-queue swap <running> <waiting>
//	commit-queue skip <name> <step>...
//	commit-queue skip <name> --all
//	commit-queue with-e2e <name> <suite>[,<suite>]... [--undo]
//	commit-queue pause <name>
//	commit-queue resume <name>
//	commit-queue status [--json]
//	commit-queue wait [--all] [--poll <duration>]
//	commit-queue dashboard [--port 4180] [--window 50] [--page <folder>] [--once]
//	commit-queue holds <name>
//	commit-queue require
//	commit-queue handoff <worker label>
//	commit-queue worker pick|list|lib
//	commit-queue target <name> <auto|local|worker>
//	commit-queue inbox serve|follow
//	commit-queue version
//
// `run` is the usual entry point. Start it detached so it outlives the
// agent that queued it:
//
//	nohup commit-queue run issue-12 "$PWD" -F msg.txt >/dev/null 2>&1 &
//
// It writes <state>/runs/<repo>/<name>.log and then <name>.exit. `wait`
// blocks until a run in this repo finishes. The state directory is shared by
// every repo on the machine unless .pre-commit.json sets
// commitQueue.scope to "repo"; COMMIT_QUEUE_DIR overrides it.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"time"

	"github.com/milehighideas/claude-hooks/internal/buildinfo"
)

const usage = `usage:
  commit-queue run [--skip-e2e | --with-e2e <suite>[,<suite>]] [--target <auto|local|worker>]
                   <name> <worktree> <git commit args...>
  commit-queue acquire <name> [--pid <owner pid>]
  commit-queue release <name>
  commit-queue move <name> <position>   reorder the line; 1 is next
  commit-queue bump <name>              move to the front of the line
  commit-queue stop <name>              abort a running commit, or leave the line
  commit-queue requeue <name> [pos]     abort a running commit and put it back in line (default #2);
                                        on hold when nothing else could take its place
  commit-queue swap <running> <waiting> give a running commit's slot to a waiting one
  commit-queue skip <name> <step>...    skip steps of a queued run ("Tests mobile", or a group: "Tests")
  commit-queue skip <name> --all        let a run commit without its remaining checks, as git's --no-verify does
  commit-queue with-e2e <name> <suite>[,<suite>]  run these e2e suites of a queued run, whatever it changes;
                                        --undo takes it back for a waiting one
  commit-queue pause <name>             freeze a running commit's checks; it keeps its slot
  commit-queue resume <name>            let a paused commit go on where it stopped, or one on hold take its turn
  commit-queue status [--json]
  commit-queue wait [--all] [--poll <duration>]
  commit-queue dashboard [--host 127.0.0.1] [--port 4180] [--window 50] [--page <folder>] [--once]
  commit-queue holds <name>     exit 0 if <name> holds a slot through a live runner
  commit-queue require          commit hook gate: refuse an agent's unqueued commit
  commit-queue handoff <label>   from a hook: free this run's local slot while its checks run on a worker
  commit-queue worker pick|list|lib  the remote worker pool (~/.config/claude-hooks/workers.json)
  commit-queue target <name> <auto|local|worker>  where a waiting run's checks run
  commit-queue inbox serve|follow  the runs that cloud sessions report, on the machine that receives them
  commit-queue version          the version this binary was built as (also --version)

Global flag (before the command): --slots <n>, or COMMIT_QUEUE_SLOTS.
`

func main() {
	os.Exit(dispatch(os.Args[1:], os.Stdout, os.Stderr))
}

func dispatch(args []string, out, errOut io.Writer) int {
	global := flag.NewFlagSet("commit-queue", flag.ContinueOnError)
	global.SetOutput(errOut)
	slots := global.Int("slots", 0, "slots in the queue (default: COMMIT_QUEUE_SLOTS, then 2)")
	showVersion := global.Bool("version", false, "print the version and exit")
	global.Usage = func() { say(errOut, "%s", usage) }
	if err := global.Parse(args); err != nil {
		return 2
	}
	if *showVersion {
		return printVersion(out)
	}
	rest := global.Args()
	if len(rest) == 0 {
		say(errOut, "%s", usage)
		return 2
	}
	cmd, cmdArgs := rest[0], rest[1:]
	switch cmd {
	case "run":
		return runCommand(cmdArgs, *slots, errOut)
	case "acquire":
		return runAcquire(cmdArgs, *slots, out, errOut)
	case "release":
		if len(cmdArgs) != 1 {
			say(errOut, "%s", usage)
			return 2
		}
		return releaseSlot(cmdArgs[0], out)
	case "move":
		if len(cmdArgs) != 2 {
			say(errOut, "%s", usage)
			return 2
		}
		return moveWaiter(cmdArgs[0], cmdArgs[1], out, errOut)
	case "bump":
		if len(cmdArgs) != 1 {
			say(errOut, "%s", usage)
			return 2
		}
		return moveWaiter(cmdArgs[0], "1", out, errOut)
	case "requeue":
		if len(cmdArgs) < 1 || len(cmdArgs) > 2 {
			say(errOut, "%s", usage)
			return 2
		}
		position := "2"
		if len(cmdArgs) == 2 {
			position = cmdArgs[1]
		}
		return requeueRun(cmdArgs[0], position, out, errOut)
	case "swap":
		if len(cmdArgs) != 2 {
			say(errOut, "%s", usage)
			return 2
		}
		return swapRuns(cmdArgs[0], cmdArgs[1], out, errOut)
	case "skip":
		if len(cmdArgs) < 2 {
			say(errOut, "%s", usage)
			return 2
		}
		if slices.Contains(cmdArgs[1:], "--all") {
			if len(cmdArgs) != 2 {
				say(errOut, "%s", usage)
				return 2
			}
			return skipAllChecks(cmdArgs[0], out, errOut)
		}
		return skipSteps(cmdArgs[0], cmdArgs[1:], out, errOut)
	case "with-e2e":
		return askE2E(cmdArgs, out, errOut)
	case "pause", "resume":
		if len(cmdArgs) != 1 {
			say(errOut, "%s", usage)
			return 2
		}
		return pauseRun(cmdArgs[0], cmd == "pause", out, errOut)
	case "stop":
		if len(cmdArgs) != 1 {
			say(errOut, "%s", usage)
			return 2
		}
		return stopRun(cmdArgs[0], out, errOut)
	case "status":
		fs := flag.NewFlagSet("status", flag.ContinueOnError)
		fs.SetOutput(errOut)
		asJSON := fs.Bool("json", false, "print JSON")
		if err := fs.Parse(cmdArgs); err != nil {
			return 2
		}
		return printStatus(*asJSON, out)
	case "wait":
		fs := flag.NewFlagSet("wait", flag.ContinueOnError)
		fs.SetOutput(errOut)
		all := fs.Bool("all", false, "wait for a run in any repo, not just this one")
		poll := fs.Duration("poll", 5*time.Second, "how often to check")
		if err := fs.Parse(cmdArgs); err != nil {
			return 2
		}
		return waitForExits(*all, *poll, out)
	case "dashboard":
		return runDashboard(cmdArgs, *slots, out, errOut)
	case "holds":
		if len(cmdArgs) != 1 {
			say(errOut, "%s", usage)
			return 2
		}
		if holdsSlot(cmdArgs[0]) {
			return 0
		}
		return 1
	case "require":
		return requireQueued(errOut)
	case "handoff":
		if len(cmdArgs) != 1 {
			say(errOut, "%s", usage)
			return 2
		}
		return handoffRun(cmdArgs[0], out, errOut)
	case "target":
		if len(cmdArgs) != 2 {
			say(errOut, "%s", usage)
			return 2
		}
		return setRunTarget(cmdArgs[0], cmdArgs[1], out, errOut)
	case "worker":
		return runWorker(cmdArgs, out, errOut)
	case "inbox":
		return runInbox(cmdArgs, out, errOut)
	case "version":
		return printVersion(out)
	default:
		say(errOut, "unknown command %q\n%s", cmd, usage)
		return 2
	}
}

// versionPrefix starts the line `commit-queue version` prints.
const versionPrefix = "commit-queue "

func printVersion(out io.Writer) int {
	say(out, "%s%s\n", versionPrefix, buildinfo.Version())
	return 0
}

// say writes to a log or terminal. A failed write there cannot be reported
// anywhere more useful, so its error is dropped on purpose.
func say(w io.Writer, format string, args ...any) {
	_, _ = fmt.Fprintf(w, format, args...)
}

func runAcquire(args []string, slots int, out, errOut io.Writer) int {
	if len(args) == 0 {
		say(errOut, "%s", usage)
		return 2
	}
	fs := flag.NewFlagSet("acquire", flag.ContinueOnError)
	fs.SetOutput(errOut)
	pid := fs.Int("pid", 0, "process that owns the slot (default: the calling shell)")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	return acquireSlot(args[0], *pid, slots, out)
}
