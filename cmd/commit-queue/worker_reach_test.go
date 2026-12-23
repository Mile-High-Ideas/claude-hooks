package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/milehighideas/claude-hooks/internal/commitqueue"
	"github.com/milehighideas/claude-hooks/internal/workerpool"
)

// quickReach shortens the wait for a worker for the rest of the test.
func quickReach(t *testing.T) {
	t.Helper()
	before, poll := reach, lossPoll
	reach = reachLimits{attempt: time.Second, pause: 5 * time.Millisecond, total: 50 * time.Millisecond}
	lossPoll = 10 * time.Millisecond
	t.Cleanup(func() { reach, lossPoll = before, poll })
}

// probesFrom answers a host's nth probe, counted from 1, with whether it is up.
func probesFrom(t *testing.T, up func(host string, n int) bool) {
	t.Helper()
	before := probeShell
	var mu sync.Mutex
	count := map[string]int{}
	probeShell = func(_ context.Context, host, _ string, _ ...string) ([]byte, error) {
		mu.Lock()
		defer mu.Unlock()
		count[host]++
		if up(host, count[host]) {
			return []byte("held=0 cpus=8 load=0"), nil
		}
		return nil, errors.New("ssh " + host + ": exit status 255")
	}
	t.Cleanup(func() { probeShell = before })
}

// poolRun commits once through the queue with hook as its pre-commit hook, and
// returns the exit code, the run's log and what the hook wrote to $SEEN.
func poolRun(t *testing.T, target, hook string, up func(host string, n int) bool) (int, string, string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell hook")
	}
	dir := isolate(t)
	withPool(t)
	quickReach(t)
	probesFrom(t, up)
	commitIdentity(t)
	repo := newRepo(t)
	writeFile(t, filepath.Join(repo, ".pre-commit.json"), `{"commitQueue": {"targets": true}}`)
	seen := filepath.Join(t.TempDir(), "seen")
	writeFile(t, seen, "")
	t.Setenv("SEEN", seen)
	writeFile(t, filepath.Join(repo, ".git", "hooks", "pre-commit"), "#!/bin/sh\necho \"$COMMIT_QUEUE_TARGET\" >> \"$SEEN\"\n"+hook+"\n")
	writeFile(t, filepath.Join(repo, "c.txt"), "c\n")
	git(t, repo, "add", "c.txt")
	info, err := resolveRepo(repo)
	if err != nil {
		t.Fatal(err)
	}
	if target != "" {
		pinOnceWaiting(t, repo, commitqueue.RunRef{Name: "pool", Repo: info.CommonDir}, target)
	}
	code := runCommit("pool", repo, []string{"-m", "feat: add c"}, 0, runOptions{})
	return code, readFile(t, filepath.Join(dir, "runs", info.Key, "pool.log")), readFile(t, seen)
}

// pinOnceWaiting pins the run to target from the moment it is in the queue. A
// run clears what an earlier one left, so the pin cannot be set before.
func pinOnceWaiting(t *testing.T, repo string, ref commitqueue.RunRef, target string) {
	t.Helper()
	q, _, _, err := openQueue(repo, 0)
	if err != nil {
		t.Fatal(err)
	}
	// Both workers count as down until the pin is set, and this machine is
	// taken, so the run waits.
	path := filepath.Join(q.Dir(), workerpool.ReachabilityFile)
	for _, name := range []string{"tower-ci", "m1-ci"} {
		st := workerpool.Status{Worker: workerpool.Worker{Name: name}, Error: "not yet"}
		if err := workerpool.RecordProbe(path, st, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	for q.SlotCount() > 0 {
		snap, err := q.Snapshot()
		if err != nil {
			t.Fatal(err)
		}
		if len(snap.Held) == q.SlotCount() {
			break
		}
		if _, err := q.Acquire(context.Background(), commitqueue.Caller{Name: "holder" + string(rune('a'+len(snap.Held))), Repo: ref.Repo}, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 1000 {
			if q.SetTarget(ref, target) == nil {
				up := workerpool.Status{Worker: workerpool.Worker{Name: target}, Reachable: true}
				_ = workerpool.RecordProbe(path, up, time.Now())
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	t.Cleanup(func() { <-done })
}

func onlyUp(hosts ...string) func(string, int) bool {
	return func(host string, _ int) bool {
		for _, h := range hosts {
			if h == host {
				return true
			}
		}
		return false
	}
}

// The failure of 2026-12-22: a record from before the machine slept no longer
// counts, so the run was sent to a worker that did not answer, and failed.
func TestAnAutoRunGoesElsewhereWhenItsWorkerDoesNotAnswer(t *testing.T) {
	code, log, seen := poolRun(t, "", "", onlyUp("m1-ci"))
	if code != 0 {
		t.Fatalf("exit %d, want 0:\n%s", code, log)
	}
	if seen != "m1-ci\n" {
		t.Errorf("the hook ran for %q, want m1-ci once", seen)
	}
	if !strings.Contains(log, "[run-commit] Tower does not answer, so no check started") {
		t.Errorf("the log does not say why it moved:\n%s", log)
	}
}

func TestAnAutoRunStaysHereWhenNoWorkerAnswers(t *testing.T) {
	code, log, seen := poolRun(t, "", "", onlyUp())
	if code != 0 || seen != "local\n" {
		t.Errorf("exit %d, hook ran for %q, want local once:\n%s", code, seen, log)
	}
}

func TestASlowConnectionIsTriedAgain(t *testing.T) {
	code, log, seen := poolRun(t, "", "", func(_ string, n int) bool { return n > 2 })
	if code != 0 || seen != "tower-ci\n" || strings.Contains(log, "requeued") {
		t.Errorf("exit %d, hook ran for %q, want tower-ci at once:\n%s", code, seen, log)
	}
}

// A pinned run goes nowhere else. It starts when its worker answers, which the
// dashboard records.
func TestAPinnedRunWaitsForItsWorker(t *testing.T) {
	var once sync.Once
	var back time.Time
	code, log, seen := poolRun(t, "m1-ci", "", func(host string, n int) bool {
		if host != "m1-ci" {
			return true
		}
		once.Do(func() {
			back = time.Now().Add(400 * time.Millisecond)
			path := filepath.Join(os.Getenv("COMMIT_QUEUE_DIR"), workerpool.ReachabilityFile)
			time.AfterFunc(600*time.Millisecond, func() {
				_ = workerpool.RecordProbe(path, workerpool.Status{Worker: workerpool.Worker{Name: "m1-ci"}, Reachable: true}, time.Now())
			})
		})
		return time.Now().After(back)
	})
	if code != 0 || seen != "m1-ci\n" {
		t.Fatalf("exit %d, hook ran for %q, want m1-ci once:\n%s", code, seen, log)
	}
	if !strings.Contains(log, "M1 does not answer") || !strings.Contains(log, "pinned to M1, which does not answer") {
		t.Errorf("the log does not say what it waits for:\n%s", log)
	}
}

// The worker answered the runner and was gone when the hook turned to it.
func TestAWorkerThatDropsOutBeforeItsChecksCostsNothing(t *testing.T) {
	for _, line := range []string{
		"commit-queue: worker tower-ci is unreachable: ssh tower-ci: exit status 255",
		"pre-commit: could not push the snapshot to tower-ci:precommit/repo.git",
		"pre-commit: lost the ssh connection to tower-ci",
	} {
		t.Run(line, func(t *testing.T) {
			hook := `[ "$(wc -l < "$SEEN")" -gt 1 ] || { echo "` + line + `" >&2; exit 1; }`
			code, log, seen := poolRun(t, "", hook, onlyUp("tower-ci", "m1-ci"))
			if code != 0 || strings.Count(seen, "\n") != 2 {
				t.Errorf("exit %d after hooks for %q, want a second go that passes:\n%s", code, seen, log)
			}
		})
	}
}

// A hook that always says so is broken in some other way.
func TestAWorkerThatKeepsDroppingOutFailsTheCommit(t *testing.T) {
	code, log, seen := poolRun(t, "", `echo "pre-commit: could not push the snapshot to tower-ci" >&2; exit 1`, onlyUp("tower-ci", "m1-ci"))
	if code == 0 || strings.Count(seen, "\n") != maxDrops+1 {
		t.Errorf("exit %d after %d hooks, want a failure after %d:\n%s", code, strings.Count(seen, "\n"), maxDrops+1, log)
	}
}

// Checks still running here cannot save a run whose worker is gone.
func TestAConnectionLostDuringTheChecksEndsTheRun(t *testing.T) {
	hook := `echo "[runner] slot 1 on tower-ci"
echo "pre-commit: lost the ssh connection to tower-ci"
sleep 60`
	begun := time.Now()
	code, log, seen := poolRun(t, "", hook, onlyUp("tower-ci", "m1-ci"))
	if code != 1 || seen != "tower-ci\n" || time.Since(begun) > 30*time.Second {
		t.Errorf("exit %d for %q after %v, want 1 at once", code, seen, time.Since(begun))
	}
	if !strings.Contains(log, "[run-commit] lost connection to Tower; nothing was committed") || !strings.Contains(log, "released slot-0") {
		t.Errorf("log:\n%s", log)
	}
}

func TestAFailedCheckIsNotALostWorker(t *testing.T) {
	code, log, seen := poolRun(t, "", `echo "[runner] slot 1 on tower-ci"; echo "Error: 1 check(s) failed"; exit 1`, onlyUp("tower-ci", "m1-ci"))
	if code != 1 || seen != "tower-ci\n" || strings.Contains(log, "lost connection") {
		t.Errorf("exit %d for %q, want one failure:\n%s", code, seen, log)
	}
}

func TestPickOnlyInAQueueRunIsPatient(t *testing.T) {
	quickReach(t)
	file := workersFile(t, twoWorkers)
	slowStart := func(_ string, n int) bool { return n > 1 }
	args := []string{"worker", "pick", "--only", "tower-ci", "--timeout", "1s", "--file", file}

	t.Setenv(runMarkerEnv, "")
	probesFrom(t, slowStart)
	if code := dispatch(args, &strings.Builder{}, &strings.Builder{}); code != exitWorkerUnavailable {
		t.Errorf("outside a run: exit %d, want %d after one try", code, exitWorkerUnavailable)
	}
	t.Setenv(runMarkerEnv, "issue-9")
	probesFrom(t, slowStart)
	if code := dispatch(args, &strings.Builder{}, &strings.Builder{}); code != 0 {
		t.Errorf("in a run: exit %d, want 0 from the second try", code)
	}
}
