package main

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/milehighideas/claude-hooks/internal/commitqueue"
	"github.com/milehighideas/claude-hooks/internal/workerpool"
)

const poolFile = `{"localLabel":"M4","workers":[
  {"name":"tower-ci","host":"tower-ci","label":"Tower","slots":1,"os":"linux"},
  {"name":"m1-ci","host":"m1-ci","label":"M1","slots":1,"os":"macos"}
]}`

// withPool points the workers file at a pool of tower-ci and m1-ci.
func withPool(t *testing.T) {
	t.Helper()
	t.Setenv(workerpool.WorkersFileEnv, workersFile(t, poolFile))
	fakeProbes(t, map[string]string{"tower-ci": "held=0 cpus=14 load=0", "m1-ci": "held=0 cpus=8 load=0"})
}

// waitingRun queues name behind a held slot in repo's queue, so it waits.
func waitingRun(t *testing.T, name string) *commitqueue.Queue {
	t.Helper()
	q, _, info, err := openQueue(".", 1)
	if err != nil {
		t.Fatal(err)
	}
	q2, _ := commitqueue.New(commitqueue.Options{Dir: q.Dir(), Slots: 1, Poll: time.Millisecond})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := q2.Acquire(ctx, commitqueue.Caller{Name: "holder", Repo: info.CommonDir}, nil, nil); err != nil {
		t.Fatal(err)
	}
	waitCtx, stop := context.WithCancel(context.Background())
	queued := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = q2.Acquire(waitCtx, commitqueue.Caller{Name: name, Repo: info.CommonDir}, func(int) { close(queued) }, nil)
	}()
	t.Cleanup(func() { stop(); <-done })
	<-queued
	return q2
}

func TestTargetCommandPinsAWaitingRun(t *testing.T) {
	isolate(t)
	withPool(t)
	chdir(t, newRepo(t))
	waitingRun(t, "issue-9")
	repo, _ := resolveRepo(".")
	q, _, _, _ := openQueue(".", 1)
	ref := commitqueue.RunRef{Name: "issue-9", Repo: repo.CommonDir}

	var out, errOut bytes.Buffer
	if code := dispatch([]string{"target", "issue-9", "m1-ci"}, &out, &errOut); code != 0 {
		t.Fatalf("target m1-ci: exit %d: %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "issue-9 will run on M1") {
		t.Errorf("output = %q", out.String())
	}
	if ctl, _ := q.ReadControl(ref); ctl.Target != "m1-ci" {
		t.Errorf("target = %q, want m1-ci", ctl.Target)
	}
	out.Reset()
	if code := dispatch([]string{"target", "issue-9", "local"}, &out, &errOut); code != 0 || !strings.Contains(out.String(), "M4 (this machine)") {
		t.Errorf("target local: exit %d, out %q", code, out.String())
	}
	if code := dispatch([]string{"target", "issue-9", "auto"}, &out, &errOut); code != 0 {
		t.Errorf("target auto: exit %d", code)
	}
	if ctl, _ := q.ReadControl(ref); ctl.Target != "" {
		t.Errorf("target after auto = %q, want none", ctl.Target)
	}
}

func TestTargetCommandRefusesAnUnknownTarget(t *testing.T) {
	isolate(t)
	withPool(t)
	chdir(t, newRepo(t))
	var errOut bytes.Buffer
	if code := dispatch([]string{"target", "issue-9", "pi"}, &bytes.Buffer{}, &errOut); code != 2 {
		t.Errorf("exit %d, want 2", code)
	}
	if !strings.Contains(errOut.String(), `unknown target "pi"`) {
		t.Errorf("stderr = %q", errOut.String())
	}
}

func TestWorkerPickOnly(t *testing.T) {
	file := workersFile(t, twoWorkers)
	cases := []struct {
		name    string
		answers map[string]string
		only    string
		code    int
		want    string
	}{
		{"a free worker", map[string]string{"m1-ci": "held=0 cpus=10 load=0"}, "m1-ci", 0, "m1-ci"},
		{"a busy worker is still chosen", map[string]string{"tower-ci": "held=2 cpus=14 load=9"}, "tower-ci", 0, "tower-ci"},
		{"an unreachable worker", map[string]string{}, "m1-ci", exitWorkerUnavailable, ""},
		{"a worker not in the file", map[string]string{}, "pi", exitWorkerUnavailable, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fakeProbes(t, tc.answers)
			var out bytes.Buffer
			code := dispatch([]string{"worker", "pick", "--only", tc.only, "--file", file}, &out, &bytes.Buffer{})
			if code != tc.code {
				t.Fatalf("exit %d, want %d", code, tc.code)
			}
			if tc.code == 0 {
				if got := evalEnv(t, out.String())["WORKER_NAME"]; got != tc.want {
					t.Errorf("WORKER_NAME = %q, want %q", got, tc.want)
				}
			}
		})
	}
}

// commitWithPool queues one commit in a repo with the given .pre-commit.json
// and returns what its hook saw in COMMIT_QUEUE_TARGET and the run log.
func commitWithPool(t *testing.T, config string) (string, string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell hook")
	}
	dir := isolate(t)
	withPool(t)
	commitIdentity(t)
	repo := newRepo(t)
	if config != "" {
		writeFile(t, filepath.Join(repo, ".pre-commit.json"), config)
	}
	seen := filepath.Join(t.TempDir(), "seen")
	writeFile(t, filepath.Join(repo, ".git", "hooks", "pre-commit"), "#!/bin/sh\nprintf '%s' \"${COMMIT_QUEUE_TARGET:-none}\" > '"+seen+"'\n")
	writeFile(t, filepath.Join(repo, "c.txt"), "c\n")
	git(t, repo, "add", "c.txt")
	if code := runCommit("pool", repo, []string{"-m", "feat: add c"}, 0, runOptions{}); code != 0 {
		t.Fatalf("runCommit = %d, want 0", code)
	}
	info, _ := resolveRepo(repo)
	log := readFile(t, filepath.Join(dir, "runs", info.Key, "pool.log"))
	return readFile(t, seen), log
}

func TestRunOfAnOptedInRepoGoesWhereTheQueueSendsIt(t *testing.T) {
	target, log := commitWithPool(t, `{"commitQueue": {"targets": true}}`)
	if target != "tower-ci" {
		t.Errorf("hook saw COMMIT_QUEUE_TARGET=%q, want tower-ci (the first free worker)", target)
	}
	if !strings.Contains(log, "[commit-slot] pool handed slot-0 back; its checks run on Tower") {
		t.Errorf("log lacks the remote hold line:\n%s", log)
	}
}

func TestRunOfARepoThatHasNotOptedInChoosesForItself(t *testing.T) {
	target, log := commitWithPool(t, "")
	if target != "none" {
		t.Errorf("hook saw COMMIT_QUEUE_TARGET=%q, want it unset", target)
	}
	if !strings.Contains(log, "holds slot-1") {
		t.Errorf("log = %s, want one of this machine's slots", log)
	}
}

// A run queued on Auto can start on a free target before anyone can pin it.
func TestRunTargetPinsFromTheStart(t *testing.T) {
	for _, target := range []string{"m1-ci", "local"} {
		code, log, seen := poolRun(t, target, "", onlyUp("tower-ci", "m1-ci"))
		if code != 0 || seen != target+"\n" {
			t.Errorf("--target %s: exit %d, the hook ran for %q:\n%s", target, code, seen, log)
		}
	}
}

func TestRunFlags(t *testing.T) {
	isolate(t)
	withPool(t)
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"an unknown worker", []string{"--target", "pi", "issue-9", "."}, `unknown target "pi"`},
		{"no worker", []string{"--target="}, `unknown target ""`},
		{"an unknown flag", []string{"--fast", "issue-9", "."}, "usage:"},
	} {
		var errOut bytes.Buffer
		if code := runCommand(tc.args, 0, &errOut); code != 2 || !strings.Contains(errOut.String(), tc.want) {
			t.Errorf("%s: exit %d, %q; want 2 and %q", tc.name, code, errOut.String(), tc.want)
		}
	}
}

func TestAChangedPinIsLoggedWithItsSourceAndTime(t *testing.T) {
	at := time.Date(2026, 12, 23, 13, 2, 38, 0, time.Local)
	for _, tt := range []struct {
		name string
		pin  commitqueue.Pin
		want string
	}{
		{"from the dashboard", commitqueue.Pin{Target: commitqueue.TargetLocal, By: "the dashboard", At: at}, "(this machine), changed from the dashboard at 13:02:38\n"},
		{"back to automatic", commitqueue.Pin{By: "the command line", At: at}, "whichever target is free (auto), changed from the command line at 13:02:38\n"},
		{"by an older commit-queue", commitqueue.Pin{Target: "gone-ci"}, "x will run on gone-ci\n"},
		{"unreadable", commitqueue.Pin{Err: errors.New("too many open files")}, "so it waits until that works: too many open files\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var log bytes.Buffer
			sayPin(&log, "x", tt.pin)
			if !strings.HasSuffix(log.String(), tt.want) {
				t.Errorf("logged %q, want it to end with %q", log.String(), tt.want)
			}
		})
	}
}

func TestRequestSource(t *testing.T) {
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"dashboard", "--port", "4180"}, "the dashboard"},
		{[]string{"--slots=2", "dashboard"}, "the dashboard"},
		{[]string{"target", "dashboard", "local"}, "the command line"},
		{nil, "the command line"},
	} {
		if got := requestSource(tt.args); got != tt.want {
			t.Errorf("requestSource(%q) = %q, want %q", tt.args, got, tt.want)
		}
	}
}
