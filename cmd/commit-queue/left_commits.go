package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/milehighideas/claude-hooks/internal/commitqueue"
	"github.com/milehighideas/claude-hooks/internal/proctree"
)

// commitRecord says which commit process a runner started, so that when the
// runner dies without ending it (a crash, a SIGKILL, a closed terminal), the
// next run can. The commit and its checks would otherwise go on in a slot the
// queue has given to someone else.
type commitRecord struct {
	Name   string   `json:"name"`
	Runner runnerID `json:"runner"`
	Commit runnerID `json:"commit"`
}

// runnerID is a process, told from a later one with the same pid by when it
// started.
type runnerID struct {
	PID     int    `json:"pid"`
	Started string `json:"started"`
}

// started looks up when a process started; tests replace it.
var started = proctree.Started

func identify(pid int) (runnerID, error) {
	at, err := started(pid)
	if err == nil && at == "" {
		err = fmt.Errorf("process %d has no known start", pid)
	}
	return runnerID{PID: pid, Started: at}, err
}

// running reports whether this very process still runs. An error means that
// is not known, and the caller must leave the process and its commit alone.
func (id runnerID) running() (bool, error) {
	if id.PID <= 1 || id.Started == "" {
		return false, fmt.Errorf("no start noted for process %d", id.PID)
	}
	if !commitqueue.ProcessAlive(id.PID) {
		return false, nil
	}
	at, err := started(id.PID)
	return at == id.Started, err
}

func commitsDir(q *commitqueue.Queue) string { return filepath.Join(q.Dir(), "commits") }

// recordCommit notes that this process started commit for name, and returns
// what removes the note once the commit is over. Without a note a commit
// still runs; only a dead runner's would then not be ended.
func recordCommit(q *commitqueue.Queue, ref commitqueue.RunRef, commit int, log io.Writer) (forget func()) {
	path := filepath.Join(commitsDir(q), commitqueue.RepoKey(ref.Repo)+"-"+commitqueue.FileSafe(ref.Name)+".json")
	runner, runnerErr := identify(os.Getpid())
	child, childErr := identify(commit)
	err := errors.Join(runnerErr, childErr)
	if err == nil {
		err = writeRecord(path, commitRecord{Name: ref.Name, Runner: runner, Commit: child})
	}
	if err != nil {
		say(log, "[run-commit] could not note the commit's process: %v\n", err)
	}
	return func() { _ = os.Remove(path) }
}

func writeRecord(path string, record commitRecord) error {
	data, err := json.Marshal(record)
	if err != nil {
		return fmt.Errorf("encode: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// endLeftCommits ends every commit whose runner is gone, with all it started.
// A run calls it once it has its slot, before its own commit starts. It acts on
// another run, so it needs proof: the runner's process is gone, or its pid now
// belongs to a process that started at another time, and the commit's pid still
// belongs to the process noted. Anything it cannot look up it leaves alone, for
// a later run to decide.
func endLeftCommits(q *commitqueue.Queue, log io.Writer) {
	entries, err := os.ReadDir(commitsDir(q))
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		path := filepath.Join(commitsDir(q), entry.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var record commitRecord
		if json.Unmarshal(data, &record) != nil {
			continue
		}
		if alive, err := record.Runner.running(); alive || err != nil {
			continue
		}
		left, err := record.Commit.running()
		if err != nil {
			continue
		}
		// Of two runs that see this, the one that takes the note acts on it.
		claimed := fmt.Sprintf("%s.%d", path, os.Getpid())
		if os.Rename(path, claimed) != nil {
			continue
		}
		if left {
			say(log, "[run-commit] the runner of %s is gone: ending its commit (pid %d) and its checks\n", record.Name, record.Commit.PID)
			proctree.End([]int{record.Commit.PID}, stopGrace)
		}
		_ = os.Remove(claimed)
	}
}
