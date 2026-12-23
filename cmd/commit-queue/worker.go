package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/milehighideas/claude-hooks/internal/workerpool"
)

// exitNotConfigured is what `worker pick` and `worker list` exit with when
// there is no workers file, so a hook can tell "no pool" (use its own
// single-runner setup) from "the pool says stay local".
const exitNotConfigured = 3

// probeShell runs the probe on a worker; tests replace it.
var probeShell workerpool.Shell = workerpool.SSHShell

const workerUsage = `usage:
  commit-queue worker pick [--only <worker>] [--needs a,b] [--prefer a,b] [--when-busy local|wait] [--timeout 4s] [--json] [--file <workers.json>]
  commit-queue worker list [--json] [--file <workers.json>]
  commit-queue worker lib
  commit-queue worker end-with <pid>
  commit-queue worker sync-control --host <h> --watch <run output> [--every 2s] [--ssh-option K=V]...

pick prints shell assignments (WORKER_NAME is empty when the run should stay
local), exits 3 when there is no workers file, and with --only exits 4
when that worker cannot take the run.

end-with runs on a worker, started by the worker library: when the connection
its output goes to closes, it ends <pid> and everything under it.
`

// runWorker dispatches `commit-queue worker <sub>`.
func runWorker(args []string, out, errOut io.Writer) int {
	if len(args) == 0 {
		say(errOut, "%s", workerUsage)
		return 2
	}
	switch args[0] {
	case "pick":
		return workerPick(args[1:], out, errOut)
	case "list":
		return workerList(args[1:], out, errOut)
	case "lib":
		say(out, "%s", workerpool.Lib)
		return 0
	case "end-with":
		return workerEndWith(args[1:], errOut)
	case "sync-control":
		return workerSyncControl(args[1:], errOut)
	default:
		say(errOut, "unknown worker command %q\n%s", args[0], workerUsage)
		return 2
	}
}

// pickOptions are `worker pick`'s flags.
type pickOptions struct {
	needs, prefer []string
	timeout       time.Duration
	asJSON        bool
	waitBusy      bool
	only          string
	file          string
}

func parsePick(args []string, errOut io.Writer) (pickOptions, bool) {
	fs := flag.NewFlagSet("worker pick", flag.ContinueOnError)
	fs.SetOutput(errOut)
	needs := fs.String("needs", "", "capabilities the worker must have, comma-separated (an OS counts: linux, macos)")
	prefer := fs.String("prefer", "", "capabilities to prefer among workers with a free slot")
	timeout := fs.Duration("timeout", 4*time.Second, "how long each worker's probe may take")
	asJSON := fs.Bool("json", false, "print JSON instead of shell assignments")
	whenBusy := fs.String("when-busy", "local", "every capable worker busy: local (stay here) or wait (queue on the best of them)")
	only := fs.String("only", "", "probe and choose this worker only, busy or not (a target a person or the queue picked); exit 4 when it cannot take the run")
	file := fs.String("file", "", "workers file (default: "+workerpool.WorkersFileEnv+", then ~/.config/claude-hooks/workers.json)")
	if err := fs.Parse(args); err != nil {
		return pickOptions{}, false
	}
	switch *whenBusy {
	case "local", "wait":
	default:
		say(errOut, "--when-busy must be local or wait, got %q\n", *whenBusy)
		return pickOptions{}, false
	}
	return pickOptions{needs: splitList(*needs), prefer: splitList(*prefer), timeout: *timeout, asJSON: *asJSON, waitBusy: *whenBusy == "wait", only: *only, file: *file}, true
}

func workerPick(args []string, out, errOut io.Writer) int {
	opts, ok := parsePick(args, errOut)
	if !ok {
		return 2
	}
	workers, code := loadWorkers(opts.file, errOut)
	if code != 0 {
		return code
	}
	if opts.only != "" {
		return pickOnly(workers, opts, out, errOut)
	}
	statuses := workerpool.Probe(context.Background(), workers, opts.timeout, probeShell)
	choice := workerpool.Pick(statuses, opts.needs, opts.prefer)
	if opts.waitBusy {
		choice = workerpool.PickOrQueue(statuses, opts.needs, opts.prefer)
	}
	if opts.asJSON {
		return writeJSON(out, errOut, choice)
	}
	writeChoiceEnv(out, choice)
	return 0
}

func workerList(args []string, out, errOut io.Writer) int {
	fs := flag.NewFlagSet("worker list", flag.ContinueOnError)
	fs.SetOutput(errOut)
	asJSON := fs.Bool("json", false, "print JSON")
	timeout := fs.Duration("timeout", 4*time.Second, "how long each worker's probe may take")
	file := fs.String("file", "", "workers file")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	workers, code := loadWorkers(*file, errOut)
	if code != 0 {
		return code
	}
	statuses := workerpool.Probe(context.Background(), workers, *timeout, probeShell)
	if *asJSON {
		return writeJSON(out, errOut, statuses)
	}
	for _, st := range statuses {
		w := st.Worker
		state := "unreachable: " + st.Error
		if st.Reachable {
			state = strconv.Itoa(st.Held) + "/" + strconv.Itoa(w.Slots) + " held, load " + strconv.FormatFloat(st.Load1, 'f', 1, 64) + " on " + strconv.Itoa(st.CPUs) + " CPUs"
		}
		if !w.IsEnabled() {
			state = "disabled"
		}
		caps := append([]string{w.OS}, w.Capabilities...)
		say(out, "%-12s %-8s %-14s %-28s %s\n", w.Name, w.Label, w.Host, strings.Join(caps, ","), state)
	}
	return 0
}

// loadWorkers reads the workers file, returning a non-zero exit code when
// there is none or it is broken.
func loadWorkers(file string, errOut io.Writer) ([]workerpool.Worker, int) {
	if file == "" {
		file = workerpool.DefaultPath()
	}
	workers, err := workerpool.Load(file)
	if errors.Is(err, workerpool.ErrNotConfigured) {
		say(errOut, "commit-queue: no workers file at %s\n", file)
		return nil, exitNotConfigured
	}
	if err != nil {
		say(errOut, "commit-queue: %v\n", err)
		return nil, 1
	}
	return workers, 0
}

// writeChoiceEnv prints the choice as single-quoted shell assignments, one
// per line, safe to eval.
func writeChoiceEnv(out io.Writer, c workerpool.Choice) {
	vars := map[string]string{"WORKER_REASON": c.Reason}
	if w := c.Worker; w != nil {
		vars["WORKER_NAME"] = w.Name
		vars["WORKER_HOST"] = w.Host
		vars["WORKER_LABEL"] = w.Label
		vars["WORKER_ROOT"] = w.Root
		vars["WORKER_SLOTS"] = strconv.Itoa(w.Slots)
		vars["WORKER_OS"] = w.OS
		vars["WORKER_CAPABILITIES"] = strings.Join(w.Capabilities, ",")
	} else {
		vars["WORKER_NAME"] = ""
	}
	keys := make([]string, 0, len(vars))
	for k := range vars {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		say(out, "%s=%s\n", k, shellQuote(vars[k]))
	}
}

// shellQuote wraps s in single quotes for sh, escaping any inside.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func splitList(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func writeJSON(out, errOut io.Writer, v any) int {
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		say(errOut, "commit-queue: %v\n", err)
		return 1
	}
	return 0
}

// handoffRun hands the calling queued run's local slot to the next waiter
// once its checks are on their way to the worker labelled worker. A pre-commit
// hook calls it; outside a queued run (COMMIT_QUEUE_RUN unset) it does
// nothing, so a hook can call it unconditionally.
func handoffRun(worker string, out, errOut io.Writer) int {
	name := os.Getenv(runMarkerEnv)
	if name == "" {
		return 0
	}
	q, _, repo, err := openQueue(".", 0)
	if err != nil {
		say(errOut, "commit-queue handoff: %v\n", err)
		return 1
	}
	slot, err := q.Handoff(name, repo.CommonDir, worker)
	if err != nil {
		say(errOut, "commit-queue handoff: %v\n", err)
		return 1
	}
	if slot > 0 {
		say(out, "[commit-slot] %s handed slot-%d back; its checks run on %s\n", name, slot, worker)
	}
	return 0
}

// exitWorkerUnavailable is what `worker pick --only` exits with when the
// named worker is not in the file, is disabled, or does not answer.
const exitWorkerUnavailable = 4

// pickOnly chooses the worker named by --only, if it can take the run.
func pickOnly(workers []workerpool.Worker, opts pickOptions, out, errOut io.Writer) int {
	pool := workerpool.Pool{Workers: workers}
	w, ok := pool.Find(opts.only)
	if !ok {
		say(errOut, "commit-queue: no worker %q in the workers file\n", opts.only)
		return exitWorkerUnavailable
	}
	choice, err := workerpool.PickOnly(probeOnly(w, opts.timeout))
	if err != nil {
		say(errOut, "commit-queue: %v\n", err)
		return exitWorkerUnavailable
	}
	if opts.asJSON {
		return writeJSON(out, errOut, choice)
	}
	writeChoiceEnv(out, choice)
	return 0
}

// probeOnly probes the one worker a run was sent to. Inside a queue run it is as
// patient as the runner, whatever the hook's timeout: the run can go nowhere
// else, and the worker answered a moment ago.
func probeOnly(w workerpool.Worker, timeout time.Duration) workerpool.Status {
	if os.Getenv(runMarkerEnv) != "" && w.IsEnabled() {
		return reachWorker(context.Background(), w)
	}
	return workerpool.Probe(context.Background(), []workerpool.Worker{w}, timeout, probeShell)[0]
}
