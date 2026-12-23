//go:build !windows

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/milehighideas/claude-hooks/internal/commitqueue"
	"github.com/milehighideas/claude-hooks/internal/workerpool"
)

// fakeSSH writes an ssh stand-in that runs the remote command here and
// logs each call, and returns its path and the log's.
func fakeSSH(t *testing.T) (ssh, calls string) {
	t.Helper()
	dir := t.TempDir()
	ssh = filepath.Join(dir, "ssh")
	calls = filepath.Join(dir, "calls.log")
	writeFile(t, ssh, `#!/bin/bash
echo "$*" >> '`+calls+`'
while [ "$#" -gt 0 ]; do
  case "$1" in -o) shift 2 ;; -*) shift ;; *) break ;; esac
done
shift
exec bash -c "$*"
`)
	if err := os.Chmod(ssh, 0o755); err != nil {
		t.Fatal(err)
	}
	return ssh, calls
}

// startSync runs syncControl in the background until the returned stop is
// called, which waits for it to end.
func startSync(t *testing.T, opts syncControlOptions) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { syncControl(ctx, opts); close(done) }()
	stopped := false
	stop = func() {
		if stopped {
			return
		}
		stopped = true
		cancel()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Error("sync-control did not stop")
		}
	}
	t.Cleanup(stop)
	return stop
}

func waitUntil(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

// A remote run of a small repo (one web app, no e2e suites, a
// worker such as m1-ci): the worker library gives the slot a control file,
// sync-control copies the Mac's to it, and a check on the worker sees a
// skip of "Tests web" asked after the run started.
func TestSyncControlCarriesAMidRunSkipToTheWorker(t *testing.T) {
	ssh, _ := fakeSSH(t)
	tmp := t.TempDir()
	root := filepath.Join(tmp, "precommit")
	output := filepath.Join(tmp, "run-output.log")
	local := filepath.Join(tmp, "control", "run.json")
	where := filepath.Join(tmp, "run.where.json")
	writeFile(t, where, `{"location":"remote","runner":"m1-ci","label":"M1","reason":"pool: free slot"}`)

	// The worker: take a slot, point the checks at its control file, then
	// a stand-in check that waits for its own skip.
	worker := exec.Command("bash", "-c", workerpool.Lib+`
trap worker_release_slot EXIT
worker_acquire_slot "$ROOT" 2
worker_use_control
for _ in $(seq 200); do
  if grep -q '"Tests web"' "$COMMIT_QUEUE_CONTROL" 2>/dev/null; then echo "check: Tests web skipped on request"; exit 0; fi
  sleep 0.05
done
echo "check: never saw the skip"; exit 1`)
	worker.Env = append(os.Environ(), "ROOT="+root, "WORKER_POLL_SECONDS=0.05")
	logFile, err := os.Create(output)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = logFile.Close() }()
	worker.Stdout = logFile
	worker.Stderr = logFile
	if err := worker.Start(); err != nil {
		t.Fatal(err)
	}

	stop := startSync(t, syncControlOptions{
		host: "m1-ci", watch: output, every: 50 * time.Millisecond, ssh: ssh,
		sshOptions: []string{"ControlPath=/tmp/precommit-ssh-%C"},
		local:      local, where: where,
	})
	remote := ""
	waitUntil(t, "the worker's control file line", func() bool {
		remote = findControlLine(output)
		return remote != ""
	})
	writeFile(t, local, `{"skip":["Tests web"]}`)

	if err := worker.Wait(); err != nil {
		t.Fatalf("worker: %v\n%s", err, readFile(t, output))
	}
	stop()
	if !strings.Contains(readFile(t, output), "check: Tests web skipped on request") {
		t.Errorf("worker output:\n%s", readFile(t, output))
	}
	if filepath.Base(remote) != "slot-1.control.json" {
		t.Errorf("control file %q, want the slot's own next to its lock", remote)
	}
	if _, err := os.Stat(remote); !os.IsNotExist(err) {
		t.Errorf("the worker's control file outlived its run: %v", err)
	}

	var got map[string]any
	if err := json.Unmarshal([]byte(readFile(t, where)), &got); err != nil {
		t.Fatal(err)
	}
	if got["liveSkips"] != true || got["runner"] != "m1-ci" || got["label"] != "M1" {
		t.Errorf("where file %v: want liveSkips set and the rest kept", got)
	}
}

// Until the worker announces a control file nothing is sent, and an
// unreadable local file is never sent over a good copy.
func TestSyncControlSendsNothingWithoutTheWorkersLine(t *testing.T) {
	ssh, calls := fakeSSH(t)
	tmp := t.TempDir()
	output := filepath.Join(tmp, "out.log")
	writeFile(t, output, "[runner] slot 1 on m1-ci\n")
	local := filepath.Join(tmp, "control.json")
	writeFile(t, local, `{"skip":["Lint"]}`)

	stop := startSync(t, syncControlOptions{host: "w", watch: output, every: 20 * time.Millisecond, ssh: ssh, local: local})
	time.Sleep(300 * time.Millisecond)
	stop()
	if _, err := os.Stat(calls); err == nil {
		t.Errorf("ssh was called before the worker named its control file:\n%s", readFile(t, calls))
	}
}

func TestSyncControlSendsOnlyChangesAndSkipsBrokenFiles(t *testing.T) {
	ssh, calls := fakeSSH(t)
	tmp := t.TempDir()
	remote := filepath.Join(tmp, "worker", "slot-1.control.json")
	if err := os.MkdirAll(filepath.Dir(remote), 0o755); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(tmp, "out.log")
	writeFile(t, output, "[worker] control file: "+remote+"\n")
	local := filepath.Join(tmp, "control.json")

	stop := startSync(t, syncControlOptions{host: "w", watch: output, every: 20 * time.Millisecond, ssh: ssh, local: local})
	waitUntil(t, "the empty list for a missing local file", func() bool {
		data, err := os.ReadFile(remote)
		return err == nil && strings.TrimSpace(string(data)) == "{}"
	})
	writeFile(t, local, `{"skip":["End-to-end tests"]}`)
	waitUntil(t, "the skip", func() bool {
		data, _ := os.ReadFile(remote)
		return strings.Contains(string(data), "End-to-end tests")
	})
	writeFile(t, local, `{"skip":[`)
	time.Sleep(200 * time.Millisecond)
	stop()

	if data := readFile(t, remote); !strings.Contains(data, "End-to-end tests") {
		t.Errorf("a broken local file replaced the good copy: %q", data)
	}
	if n := bytes.Count([]byte(readFile(t, calls)), []byte("\n")); n != 2 {
		t.Errorf("%d ssh calls, want 2 (one per change)", n)
	}
}

func TestSyncControlWithoutARunControlFileDoesNothing(t *testing.T) {
	isolate(t)
	var errOut bytes.Buffer
	if code := runWorker([]string{"sync-control", "--host", "w", "--watch", "/nonexistent"}, &bytes.Buffer{}, &errOut); code != 0 {
		t.Errorf("exit %d: %s", code, errOut.String())
	}
	if code := runWorker([]string{"sync-control", "--host", "w"}, &bytes.Buffer{}, &errOut); code != 2 {
		t.Errorf("without --watch: exit %d, want 2", code)
	}
}

// A check that fails on the worker ends the run's e2e suites, also those that
// run on this machine, and also when it is the last thing the worker says.
func TestSyncControlEndsTheSuitesHereWhenACheckFailsOnTheWorker(t *testing.T) {
	ssh, _ := fakeSSH(t)
	tmp := t.TempDir()
	remote := filepath.Join(tmp, "worker", "slot-1.control.json")
	if err := os.MkdirAll(filepath.Dir(remote), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, last := range []bool{false, true} {
		output := filepath.Join(tmp, fmt.Sprintf("out-%v.log", last))
		local := filepath.Join(tmp, fmt.Sprint(last), "control", "key", "run.json")
		writeFile(t, output, "[worker] control file: "+remote+"\n  ❌ Lint (10:00:01, 1s)\n")
		writeFile(t, local, `{"skip":["Tests web"]}`)
		every := 20 * time.Millisecond
		if last {
			every = time.Hour
		}
		stop := startSync(t, syncControlOptions{host: "w", watch: output, every: every, ssh: ssh, local: local})
		waitUntil(t, "the first copy", func() bool {
			data, _ := os.ReadFile(remote)
			return strings.Contains(string(data), "Tests web")
		})
		if ctl, _ := commitqueue.ReadControlFile(local); ctl.EndSuites != "" {
			t.Errorf("ended the suites for a failure that does not end them: %+v", ctl)
		}
		writeFile(t, output, readFile(t, output)+commitqueue.EndingSuitesPrefix+"Typecheck failed\n")
		if !last {
			waitUntil(t, "the early end", func() bool {
				ctl, _ := commitqueue.ReadControlFile(local)
				return ctl.EndSuites != ""
			})
		}
		stop()
		ctl, err := commitqueue.ReadControlFile(local)
		if err != nil || ctl.EndSuites != "Typecheck failed" || len(ctl.Skip) != 1 {
			t.Errorf("last=%v: control = %+v, %v", last, ctl, err)
		}
		_ = os.Remove(remote)
	}
}
