//go:build !windows

package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/milehighideas/claude-hooks/internal/commitqueue"
	"github.com/milehighideas/claude-hooks/internal/workerpool"
)

// These tests end runs in every way a run can end, against the real
// pre-commit binary, and look for processes the run started that are still
// there. The "suites" are shells that sleep.

// treeSuite is a test suite with children of every kind a real one leaves:
// one in its own group, one in a session of its own, and under it one more.
// Each start appends its pid to $PIDS. %s is a line run first.
const treeSuite = `#!/bin/sh
%s
echo $$ >> "$PIDS"
sleep 300 & echo $! >> "$PIDS"
perl -e 'use POSIX; setsid(); open F, ">>", $ENV{PIDS}; print F "$$\n"; close F; if (!fork) { open F, ">>", $ENV{PIDS}; print F "$$\n"; close F; exec "sleep", "300" } sleep 300' &
echo up >> "$PIDS.up"
wait
`

type treeRun struct {
	t      *testing.T
	repo   string
	state  string
	pids   string
	runner *exec.Cmd
	exited chan error
}

// startTreeRun commits, through a runner, in a repository whose hook runs
// pre-commit with one app's tests as treeSuite. config is merged into its
// .pre-commit.json.
func startTreeRun(t *testing.T, config, firstLine string) *treeRun {
	t.Helper()
	bin := builtBinary(t, "pre-commit")
	state := isolate(t)
	commitIdentity(t)
	repo := newRepo(t)
	chdir(t, repo)
	tmp := t.TempDir()
	suite := filepath.Join(tmp, "suite")
	writeFile(t, suite, fmt.Sprintf(treeSuite, firstLine))
	hook := filepath.Join(repo, ".git", "hooks", "pre-commit")
	writeFile(t, hook, "#!/bin/sh\nexec "+bin+" --no-lock\n")
	for _, script := range []string{suite, hook} {
		if err := os.Chmod(script, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, filepath.Join(repo, ".pre-commit.json"), fmt.Sprintf(`{
  "packageManager": %q, "reportDir": %q,
  "apps": { "web": { "path": "apps/web", "filter": "web" } },
  "features": { "tests": true }%s
}`, suite, filepath.Join(tmp, "reports"), config))
	writeFile(t, filepath.Join(repo, "apps", "web", "a.txt"), "a\n")
	git(t, repo, "add", "apps")

	run := &treeRun{t: t, repo: repo, state: state, pids: filepath.Join(tmp, "pids"), exited: make(chan error, 1)}
	run.runner = exec.Command(builtBinary(t, "commit-queue"), "run", "tree", repo, "-m", "feat: a tree")
	run.runner.Env = append(os.Environ(), "PIDS="+run.pids)
	if err := run.runner.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { run.exited <- run.runner.Wait() }()
	t.Cleanup(func() {
		_ = run.runner.Process.Kill()
		for _, pid := range run.started() {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	})
	run.waitForStarts(1)
	return run
}

// waitForStarts waits until n suites have started all their children.
func (r *treeRun) waitForStarts(n int) {
	r.t.Helper()
	waitFor(r.t, 30*time.Second, "the suite's processes", func() bool {
		up, _ := os.ReadFile(r.pids + ".up")
		return bytes.Count(up, []byte("up")) >= n && len(r.started()) >= 4*n
	})
}

func (r *treeRun) started() []int {
	data, _ := os.ReadFile(r.pids)
	var pids []int
	for _, field := range strings.Fields(string(data)) {
		if pid, err := strconv.Atoi(field); err == nil {
			pids = append(pids, pid)
		}
	}
	return pids
}

// assertNoneLeft fails with what is still running after wait.
func (r *treeRun) assertNoneLeft(wait time.Duration) {
	r.t.Helper()
	deadline := time.Now().Add(wait)
	for {
		var left []string
		for _, pid := range r.started() {
			if pidAlive(pid) {
				out, _ := exec.Command("ps", "-o", "pid=,ppid=,pgid=,args=", "-p", strconv.Itoa(pid)).Output()
				left = append(left, strings.TrimSpace(string(out)))
			}
		}
		if len(left) == 0 {
			return
		}
		if time.Now().After(deadline) {
			r.t.Fatalf("%d of %d processes the run started are still running:\n%s", len(left), len(r.started()), strings.Join(left, "\n"))
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// assertEnded fails unless pids have all ended. One that has, but that init has
// not collected yet, still answers a signal for a moment.
func (r *treeRun) assertEnded(pids []int) {
	r.t.Helper()
	waitFor(r.t, 2*time.Second, "the first attempt's processes to be gone", func() bool {
		return !slices.ContainsFunc(pids, pidAlive)
	})
}

func (r *treeRun) command(args ...string) {
	r.t.Helper()
	var out, errOut bytes.Buffer
	if code := dispatch(args, &out, &errOut); code != 0 {
		r.t.Fatalf("%v exited %d: %s", args, code, errOut.String())
	}
}

func (r *treeRun) waitForExit() {
	r.t.Helper()
	select {
	case err := <-r.exited:
		r.t.Logf("the runner exited: %v", err)
	case <-time.After(30 * time.Second):
		r.t.Fatal("the runner did not exit")
	}
}

func TestStopEndsTheWholeTree(t *testing.T) {
	run := startTreeRun(t, "", "")
	run.command("stop", "tree")
	run.waitForExit()
	run.assertNoneLeft(3 * time.Second)
}

// A stopped suite fails, and a failed suite is retried: the retry must not
// start once the run is being stopped.
func TestStopDoesNotLeaveARetry(t *testing.T) {
	run := startTreeRun(t, `, "testConfig": { "retries": 50 }`, "")
	run.command("stop", "tree")
	run.waitForExit()
	time.Sleep(time.Second)
	run.assertNoneLeft(3 * time.Second)
}

func TestRequeueEndsTheFirstAttempt(t *testing.T) {
	t.Setenv("COMMIT_QUEUE_SLOTS", "1")
	run := startTreeRun(t, "", "")
	first := run.started()
	// Someone else is waiting, so the run goes back in, not on hold; asked for
	// #1, it is served before them.
	queueTickets(t, "someone-else")
	run.command("requeue", "tree", "1")
	run.waitForStarts(2)
	run.assertEnded(first)
	run.command("stop", "tree")
	run.waitForExit()
	run.assertNoneLeft(3 * time.Second)
}

// With nobody to take its place, a requeued run would start over at once. It
// waits on hold instead, with nothing left running, until it is resumed.
func TestRequeueOnAnEmptyLineHoldsTheRun(t *testing.T) {
	run := startTreeRun(t, "", "")
	first := run.started()
	run.command("requeue", "tree")
	q, _, _, err := openQueue(run.repo, 0)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, 30*time.Second, "the run to go on hold", func() bool {
		snap, err := q.Snapshot()
		return err == nil && len(snap.Held) == 0 && len(snap.Waiting) == 1 && snap.Waiting[0].HeldAt > 0
	})
	run.assertNoneLeft(3 * time.Second)
	time.Sleep(2 * time.Second)
	if got := run.started(); len(got) != len(first) {
		t.Fatalf("the held run started again: %d processes, then %d", len(first), len(got))
	}
	run.command("resume", "tree")
	run.waitForStarts(2)
	logs, err := filepath.Glob(filepath.Join(run.state, "runs", "*", "tree.log"))
	if err != nil || len(logs) != 1 {
		t.Fatalf("the run's log: %v, %v", logs, err)
	}
	if log := readFile(t, logs[0]); strings.Count(log, "no longer on hold") != 1 {
		t.Errorf("the log does not say once that the run was resumed:\n%s", log)
	}
	run.command("stop", "tree")
	run.waitForExit()
	run.assertNoneLeft(3 * time.Second)
}

func TestSkipEndsTheWholeStep(t *testing.T) {
	t.Setenv("CLAUDECODE", "")
	t.Setenv("AI_AGENT", "")
	run := startTreeRun(t, "", "")
	run.command("skip", "tree", "Tests")
	run.waitForExit()
	run.assertNoneLeft(5 * time.Second)
}

// A runner that is killed cannot end its commit; the next run does, before its
// own checks start.
func TestTheNextRunEndsADeadRunnersCommit(t *testing.T) {
	run := startTreeRun(t, "", "")
	first := run.started()
	if err := run.runner.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	run.waitForExit()

	next := exec.Command(builtBinary(t, "commit-queue"), "run", "next", run.repo, "-m", "feat: also never lands")
	next.Env = run.runner.Env
	if err := next.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { run.exited <- next.Wait() }()
	t.Cleanup(func() { _ = next.Process.Kill() })
	run.waitForStarts(2)

	run.assertEnded(first)
	// It is still running, so it has a log and no exit file yet.
	logs, err := filepath.Glob(filepath.Join(run.state, "runs", "*", "next.log"))
	if err != nil || len(logs) != 1 {
		t.Fatalf("logs %v, %v", logs, err)
	}
	if log := readFile(t, logs[0]); !strings.Contains(log, "the runner of tree is gone") {
		t.Errorf("the log does not say so:\n%s", log)
	}
	run.command("stop", "next")
	run.waitForExit()
	run.assertNoneLeft(3 * time.Second)
}

// A live run's commit, and a process that only has a noted one's pid, are
// never ended.
func TestEndLeftCommitsLeavesOthersAlone(t *testing.T) {
	q, err := commitqueue.New(commitqueue.Options{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	bystander := exec.Command("sleep", "60")
	if err := bystander.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = bystander.Process.Kill(); _ = bystander.Wait() })
	process, err := identify(bystander.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	self, err := identify(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	gone := runnerID{PID: 1 << 22, Started: "long ago"}
	reused := runnerID{PID: process.PID, Started: "long ago"}
	records := map[string]commitRecord{
		"live-runner.json":   {Name: "live", Runner: self, Commit: process},
		"reused-pid.json":    {Name: "reused", Runner: gone, Commit: reused},
		"never-started.json": {Name: "unknown", Runner: gone, Commit: runnerID{PID: process.PID}},
	}
	for name, record := range records {
		if err := writeRecord(filepath.Join(commitsDir(q), name), record); err != nil {
			t.Fatal(err)
		}
	}

	endLeftCommits(q, io.Discard)

	if alive, err := process.running(); err != nil || !alive {
		t.Errorf("ended a process that was not a dead runner's commit (%v)", err)
	}
	// What cannot be told for certain is left for a later run to decide.
	left, _ := os.ReadDir(commitsDir(q))
	var names []string
	for _, entry := range left {
		names = append(names, entry.Name())
	}
	if strings.Join(names, " ") != "live-runner.json never-started.json" {
		t.Errorf("notes left: %v, want the live run's and the unclear one", names)
	}
}

// Skipping every check of a running commit ends its suite, with all it
// started, and the commit lands.
func TestSkipAllOfARunningCommitEndsItsSuiteAndCommits(t *testing.T) {
	t.Setenv("CLAUDECODE", "")
	t.Setenv("AI_AGENT", "")
	run := startTreeRun(t, "", "")
	run.command("skip", "tree", "--all")
	run.waitForExit()
	run.assertNoneLeft(5 * time.Second)
	log, exit := runResult(t, run.state, run.repo, "tree")
	if exit != "0" || !strings.Contains(log, "all remaining checks skipped on request") {
		t.Errorf("exit %q, log:\n%s", exit, log)
	}
	if strings.Contains(log, "--no-verify") {
		t.Errorf("pre-commit let the commit through, so it should not be made a second way:\n%s", log)
	}
	if got := git(t, run.repo, "log", "--format=%s"); got != "feat: a tree\ninitial" {
		t.Errorf("history %q, want exactly one new commit", got)
	}
}

// On a worker, the run's output goes to its ssh connection. When that closes
// the whole run ends and its slot is free; here a pipe stands in for ssh.
func TestAWorkersRunEndsWithItsConnection(t *testing.T) {
	tmp := t.TempDir()
	root := filepath.Join(tmp, "precommit")
	pidFile := filepath.Join(tmp, "pids")
	command := filepath.Join(tmp, "bin", "commit-queue")
	writeFile(t, command, "#!/bin/sh\nexec "+builtBinary(t, "commit-queue")+" \"$@\"\n")
	suite := filepath.Join(tmp, "suite")
	writeFile(t, suite, fmt.Sprintf(treeSuite, ""))
	for _, script := range []string{command, suite} {
		if err := os.Chmod(script, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	remote := exec.Command("bash", "-s")
	remote.Stdin = strings.NewReader(workerpool.Lib + `
trap worker_release_slot EXIT
main() { worker_acquire_slot "$ROOT" 1 || exit 1; "$SUITE"; }
main </dev/null
`)
	remote.Stdout = write
	remote.Env = append(os.Environ(), "PATH="+filepath.Dir(command)+":"+os.Getenv("PATH"), "ROOT="+root, "SUITE="+suite, "PIDS="+pidFile)
	startInOwnProcessGroup(remote)
	if err := remote.Start(); err != nil {
		t.Fatal(err)
	}
	_ = write.Close()
	run := &treeRun{t: t, pids: pidFile, exited: make(chan error, 1), runner: remote}
	go func() { run.exited <- remote.Wait() }()
	t.Cleanup(func() {
		_ = killGroup(remote)
		for _, pid := range run.started() {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	})
	run.waitForStarts(1)
	time.Sleep(2500 * time.Millisecond)
	if len(run.exited) > 0 {
		t.Fatal("the run ended while its connection was open")
	}

	_ = read.Close()

	run.waitForExit()
	run.assertNoneLeft(3 * time.Second)
	if _, err := os.Stat(filepath.Join(root, "slot-1.lock")); !os.IsNotExist(err) {
		t.Errorf("the slot is still held: %v", err)
	}
}
