package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/milehighideas/claude-hooks/internal/commitqueue"
)

// WhereFile's liveSkips key, which sync-control sets once the worker has a
// control file, so the dashboard offers mid-run skips for remote checks.
const liveSkipsKey = "liveSkips"

// controlFileLine is the worker library's announcement of its slot's
// control file (worker_use_control).
var controlFileLine = regexp.MustCompile(`^\[worker\] control file: (\S.*?)\s*$`)

// endingSuitesLine is what pre-commit prints on the worker when a failed check
// ends the run's e2e suites.
var endingSuitesLine = regexp.MustCompile(`^` + regexp.QuoteMeta(commitqueue.EndingSuitesPrefix) + `(\S.*?)\s*$`)

const syncControlUsage = `usage:
  commit-queue worker sync-control --host <ssh host> --watch <run output file>
      [--every 2s] [--ssh-option Key=Value]... [--ssh <client>]

Runs beside a remote pre-commit run, on this machine. Once the run's output
(--watch) names the worker's control file ("[worker] control file: <path>",
from worker_use_control), it copies this run's control file
($COMMIT_QUEUE_CONTROL) there every --every while it changes, through
--ssh-option (a ControlPath, to share the run's connection), and marks the
run's where file ($COMMIT_QUEUE_WHERE_FILE) liveSkips. When the output says a
failed check ends the run's e2e suites, it notes that in the control file, for
the suites that run on this machine. It prints nothing and
always exits 0; SIGTERM stops it after the copy in progress, if any.
`

// syncControlOptions are sync-control's flags.
type syncControlOptions struct {
	host       string
	watch      string
	every      time.Duration
	sshOptions []string
	ssh        string
	// local and where are this run's control and where files (the
	// commit-queue runner's COMMIT_QUEUE_CONTROL and COMMIT_QUEUE_WHERE_FILE).
	local string
	where string
}

// repeated collects a flag given more than once.
type repeated []string

func (r *repeated) String() string     { return strings.Join(*r, ",") }
func (r *repeated) Set(v string) error { *r = append(*r, v); return nil }

func parseSyncControl(args []string, errOut io.Writer) (syncControlOptions, bool) {
	fs := flag.NewFlagSet("worker sync-control", flag.ContinueOnError)
	fs.SetOutput(errOut)
	fs.Usage = func() { say(errOut, "%s", syncControlUsage) }
	host := fs.String("host", "", "the worker's ssh host")
	watch := fs.String("watch", "", "the remote run's output, as it streams in")
	every := fs.Duration("every", 2*time.Second, "how often to copy the control file while it changes")
	ssh := fs.String("ssh", "ssh", "ssh client")
	var options repeated
	fs.Var(&options, "ssh-option", "an ssh -o option, such as ControlPath=/tmp/precommit-ssh-%C (repeatable)")
	if err := fs.Parse(args); err != nil {
		return syncControlOptions{}, false
	}
	if *host == "" || *watch == "" || *every <= 0 {
		say(errOut, "%s", syncControlUsage)
		return syncControlOptions{}, false
	}
	return syncControlOptions{
		host:       *host,
		watch:      *watch,
		every:      *every,
		ssh:        *ssh,
		sshOptions: options,
		local:      os.Getenv(ControlEnv),
		where:      os.Getenv(WhereFileEnv),
	}, true
}

// workerSyncControl is `commit-queue worker sync-control`. A run with no
// control file of its own (not started by `commit-queue run`) has nothing
// to send, and it returns at once.
func workerSyncControl(args []string, errOut io.Writer) int {
	opts, ok := parseSyncControl(args, errOut)
	if !ok {
		return 2
	}
	if opts.local == "" {
		return 0
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	syncControl(ctx, opts)
	return 0
}

// syncControl waits for the worker's control file to be announced, then
// copies the local control file to it whenever it changed, until ctx ends.
// A copy in progress is never cut short: a cut-off write could leave the
// worker a half file. Errors are left for the next round.
func syncControl(ctx context.Context, opts syncControlOptions) {
	remote := waitForControlLine(ctx, opts.watch)
	if remote == "" {
		return
	}
	markLiveSkips(opts.where)
	var sent []byte
	ended := false
	for {
		// Before the wait, and once more when the run is over: a check that
		// fails last ends the worker's run at once.
		ended = ended || endLocalSuites(opts)
		if data, ok := readLocalControl(opts.local); ok && !bytes.Equal(data, sent) {
			if pushControl(opts, remote, data) == nil {
				sent = data
			}
		}
		select {
		case <-ctx.Done():
			if !ended {
				endLocalSuites(opts)
			}
			return
		case <-time.After(opts.every):
		}
	}
}

// endLocalSuites passes on that a check failed on the worker, when its output
// says it ends the run's e2e suites: this machine may run some of them. It
// reports whether that is done.
func endLocalSuites(opts syncControlOptions) bool {
	reason := findInOutput(opts.watch, endingSuitesLine)
	return reason != "" && commitqueue.EndSuites(opts.local, reason) == nil
}

// waitForControlLine polls the run's output for the worker's control file
// line and returns the path, or "" when ctx ends first.
func waitForControlLine(ctx context.Context, path string) string {
	for {
		if remote := findControlLine(path); remote != "" {
			return remote
		}
		select {
		case <-ctx.Done():
			return ""
		case <-time.After(250 * time.Millisecond):
		}
	}
}

func findControlLine(path string) string {
	return findInOutput(path, controlFileLine)
}

// findInOutput returns what line captures in the first line of path it matches,
// or "".
func findInOutput(path string, line *regexp.Regexp) string {
	file, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer func() { _ = file.Close() }()
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 64<<10), 1<<20)
	for scanner.Scan() {
		if m := line.FindStringSubmatch(scanner.Text()); m != nil {
			return m[1]
		}
	}
	return ""
}

// readLocalControl reads this run's control file. Missing is an empty skip
// list, sent as {} so a skip list never goes stale on the worker; a file
// that does not parse is skipped this round.
func readLocalControl(path string) ([]byte, bool) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return []byte("{}\n"), true
	}
	if err != nil || !json.Valid(data) {
		return nil, false
	}
	return data, true
}

// pushControl writes data to remote on the worker through a temporary file
// and a rename, so pre-commit never reads a half-written copy.
func pushControl(opts syncControlOptions, remote string, data []byte) error {
	quoted := shellQuote(remote)
	args := []string{"-o", "BatchMode=yes"}
	for _, option := range opts.sshOptions {
		args = append(args, "-o", option)
	}
	args = append(args, opts.host, fmt.Sprintf("cat > %s.tmp && mv -f %s.tmp %s", quoted, quoted, quoted))
	cmd := exec.Command(opts.ssh, args...)
	cmd.Stdin = bytes.NewReader(data)
	return cmd.Run()
}

// markLiveSkips sets liveSkips in the run's where file, keeping every other
// key as the hook wrote it. No where file (a hook that records none) is
// left alone.
func markLiveSkips(path string) {
	if path == "" {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var where map[string]json.RawMessage
	if json.Unmarshal(data, &where) != nil || where == nil {
		return
	}
	where[liveSkipsKey] = json.RawMessage("true")
	out, err := json.Marshal(where)
	if err != nil {
		return
	}
	tmp := filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+".tmp")
	if os.WriteFile(tmp, append(out, '\n'), 0o644) == nil {
		_ = os.Rename(tmp, path)
	}
}
