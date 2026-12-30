package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/milehighideas/claude-hooks/internal/cloudinbox"
	"github.com/milehighideas/claude-hooks/internal/queuedash"
	"github.com/milehighideas/claude-hooks/internal/workerpool"
)

// runShared commits in a new repository that reports to address, and returns
// the exit code and the run's log.
func runShared(t *testing.T, address, hook string) (int, string) {
	t.Helper()
	state := isolate(t)
	t.Setenv(InboxEnv, address)
	t.Setenv(sessionEnv, "cse_01Ab")
	repo := newRepo(t)
	writeFile(t, filepath.Join(repo, ".git", "hooks", "pre-commit"), "#!/bin/sh\n"+hook+"\n")
	writeFile(t, filepath.Join(repo, "a.txt"), "a\n")
	git(t, repo, "add", ".")
	git(t, repo, "config", "user.name", "Test")
	git(t, repo, "config", "user.email", "test@example.com")
	code := runCommit("one", repo, []string{"-m", "feat: one"}, 0, runOptions{})
	logs, _ := filepath.Glob(filepath.Join(state, "runs", "*", "one.log"))
	if len(logs) != 1 {
		t.Fatalf("found %d logs", len(logs))
	}
	return code, readFile(t, logs[0])
}

func TestRunReportsItsResult(t *testing.T) {
	for _, tt := range []struct {
		name, hook string
		want       int
	}{
		{"passed", "exit 0", 0},
		{"failed", "echo broken; exit 1", 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			inbox := t.TempDir()
			store, err := cloudinbox.OpenStore(inbox)
			if err != nil {
				t.Fatal(err)
			}
			server := httptest.NewServer(cloudinbox.NewServer(store, nil))
			defer server.Close()
			if code, _ := runShared(t, server.URL, tt.hook); code != tt.want {
				t.Fatalf("exit code %d, want %d", code, tt.want)
			}
			files, _ := filepath.Glob(filepath.Join(inbox, "*.json"))
			if len(files) != 1 {
				t.Fatalf("the inbox has %d runs, want 1", len(files))
			}
			var entry cloudinbox.Entry
			if err := json.Unmarshal([]byte(readFile(t, files[0])), &entry); err != nil {
				t.Fatal(err)
			}
			run := entry.Report.Run
			if run.State != queuedash.StateFinished || run.ExitCode == nil || *run.ExitCode != tt.want {
				t.Errorf("state %s, exit code %v; want finished with %d", run.State, run.ExitCode, tt.want)
			}
			if run.Where.Label != queuedash.CloudLabel || entry.Report.Session != "cse_01Ab" {
				t.Errorf("where %+v, session %q", run.Where, entry.Report.Session)
			}
			if !strings.Contains(entry.Report.Log, "feat: one") {
				t.Errorf("log %q", entry.Report.Log)
			}
		})
	}
}

func TestRunGoesOnWithoutTheInbox(t *testing.T) {
	var asked atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked.Add(1)
		http.Error(w, "sign in first", http.StatusForbidden)
	}))
	defer server.Close()
	code, log := runShared(t, server.URL, "sleep 1")
	if code != 0 {
		t.Errorf("exit code %d, want the commit made", code)
	}
	if asked.Load() == 0 {
		t.Error("nothing was sent")
	}
	if n := strings.Count(log, "the shared dashboard does not get this run"); n != 1 || !strings.Contains(log, "sign in first") {
		t.Errorf("the log says it %d times, want once with the reason:\n%s", n, log)
	}
}

func TestLogEnd(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log")
	writeFile(t, path, "first\nsecond\nthird\n")
	if got := logEnd(path, 100); got != "first\nsecond\nthird\n" {
		t.Errorf("whole log: %q", got)
	}
	if got := logEnd(path, 10); got != "third\n" {
		t.Errorf("cut log: %q, want whole lines", got)
	}
	if got := logEnd(path+"-none", 10); got != "" {
		t.Errorf("no log: %q", got)
	}
}

func TestInboxFlags(t *testing.T) {
	var out, errOut bytes.Buffer
	dir := filepath.Join(t.TempDir(), "in")
	for _, args := range [][]string{
		{},
		{"read"},
		{"serve", "--host", "0.0.0.0", "--dir", dir},
		{"serve", "--from", "example.com", "--dir", dir},
	} {
		if code := runInbox(args, &out, &errOut); code != 2 {
			t.Errorf("inbox %v: exit %d, want 2", args, code)
		}
	}
	if _, err := os.Stat(dir); err == nil {
		t.Error("a refused command made its folder")
	}
}

func TestCloudInboxHost(t *testing.T) {
	isolate(t)
	if got := cloudInboxHost(); got != "" {
		t.Errorf("without a workers file: %q", got)
	}
	path := filepath.Join(t.TempDir(), "workers.json")
	writeFile(t, path, `{"cloudInbox":" tower "}`)
	t.Setenv(workerpool.WorkersFileEnv, path)
	if got := cloudInboxHost(); got != "tower" {
		t.Errorf("got %q", got)
	}
}
