package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/milehighideas/claude-hooks/internal/commitqueue"
)

// waitForE2ELock takes the first free lock of paths, retrying until deadline,
// and returns it with its index. Closing the returned file releases it;
// the files are never removed, so a waiting process always locks the same
// files.
func waitForE2ELock(w io.Writer, paths []string, deadline time.Time) (*os.File, int, error) {
	return waitForE2ELockUnlessSkipped(w, paths, deadline, "")
}

// e2eLockPoll is how often a waiting suite looks for a free lock.
var e2eLockPoll = 2 * time.Second

// A suite that has just come looks often, and does not say yet that it waits:
// the one before it may be about to take a free lock and leave the line.
var (
	e2eJustCame     = 2 * time.Second
	e2eJustCamePoll = 50 * time.Millisecond
)

// waitForE2ELockUnlessSkipped is waitForE2ELock that gives up with
// errStepSkipped as soon as step is asked to be skipped, so a suite still
// queued behind another e2e run does not hold the commit until it gets
// the lock only to be skipped. It gives up with errSuiteEnded once the suites
// are ended early.
//
// Waiting suites are served first come, first served, across every process on
// the machine. One that is paused steps aside, and takes its place again after.
func waitForE2ELockUnlessSkipped(w io.Writer, paths []string, deadline time.Time, step string) (*os.File, int, error) {
	if err := os.MkdirAll(filepath.Dir(paths[0]), 0o755); err != nil {
		return nil, 0, fmt.Errorf("create e2e lock dir: %w", err)
	}
	began, pausedAtStart := time.Now(), steps.pausedTime()
	place, err := joinE2ELine(paths, began)
	if err != nil {
		return nil, 0, err
	}
	defer func() { place.leave() }()
	announced := ""
	for {
		if step != "" && steps.skipRequested(step) {
			return nil, 0, errStepSkipped
		}
		if step != "" && steps.endReason() != "" {
			return nil, 0, errSuiteEnded
		}
		if steps.pauseRequested() {
			place.leave()
			time.Sleep(e2eLockPoll)
			continue
		}
		if err := place.rejoin(); err != nil {
			return nil, 0, err
		}
		if place.first() {
			for index, path := range paths {
				if lock, err := tryLockFile(path); err == nil {
					recordE2EHolder(lock, step)
					return lock, index, nil
				}
			}
		}
		holders := e2eHolders(paths)
		if time.Now().After(deadline.Add(steps.pausedTime() - pausedAtStart)) {
			return nil, 0, fmt.Errorf("waited %s for an e2e slot, held by %s",
				shortDuration(time.Since(began).Round(time.Second)), holders)
		}
		if time.Since(began) < e2eJustCame {
			time.Sleep(e2eJustCamePoll)
			continue
		}
		if step != "" && holders != announced {
			stepLine(w, "  ⏳ %s waits for an e2e slot, held by %s\n", shownAs(step), holders)
			announced = holders
		}
		time.Sleep(e2eLockPoll)
	}
}

// e2ePlace is a waiting suite's place in the machine's line for e2e locks: a
// file named after when it came, which it keeps locked while it waits. A place
// whose process is gone is unlocked, and counts for nothing.
type e2ePlace struct {
	path string
	file *os.File
}

// e2ePlaces tells apart the suites of one process that came at once.
var e2ePlaces atomic.Int64

// joinE2ELine takes a place at the end of the line for paths.
func joinE2ELine(paths []string, came time.Time) (*e2ePlace, error) {
	dir := e2eLineDir(paths)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create the e2e line: %w", err)
	}
	name := fmt.Sprintf("%020d-%d-%d", came.UnixNano(), os.Getpid(), e2ePlaces.Add(1))
	place := &e2ePlace{path: filepath.Join(dir, name)}
	return place, place.rejoin()
}

// e2eLineDir holds the places of the suites that wait for paths. Every
// repository with slots shares one line, however many slots it has.
func e2eLineDir(paths []string) string {
	base := strings.TrimSuffix(paths[0], filepath.Ext(paths[0]))
	return strings.TrimSuffix(base, "-1") + "-line"
}

// rejoin takes the place, where it was, unless it is held already.
func (p *e2ePlace) rejoin() error {
	if p.file != nil {
		return nil
	}
	file, err := tryLockFile(p.path)
	if err != nil {
		return fmt.Errorf("take a place in the e2e line: %w", err)
	}
	p.file = file
	return nil
}

// leave gives the place up.
func (p *e2ePlace) leave() {
	if p.file == nil {
		return
	}
	_ = os.Remove(p.path)
	_ = p.file.Close()
	p.file = nil
}

// newPlaceAge is how old a place must be before it is checked for being left
// behind: a new one may not be locked yet.
const newPlaceAge = 10 * time.Second

// first reports whether nobody who still waits came before p. It removes places
// left behind.
func (p *e2ePlace) first() bool {
	entries, err := os.ReadDir(filepath.Dir(p.path))
	if err != nil {
		return true
	}
	for _, entry := range entries { // by name, so by when they came
		if entry.Name() >= filepath.Base(p.path) {
			return true
		}
		path := filepath.Join(filepath.Dir(p.path), entry.Name())
		if info, err := entry.Info(); err != nil || time.Since(info.ModTime()) < newPlaceAge {
			if err == nil {
				return false
			}
			continue // gone meanwhile
		}
		left, err := tryLockFile(path)
		if err != nil {
			return false
		}
		_ = os.Remove(path)
		_ = left.Close()
	}
	return true
}

// e2eHolder is what a suite writes into the lock file it holds, for those who
// wait for it.
type e2eHolder struct {
	// Run is the commit queue's run, or the folder the commit is made in.
	Run  string `json:"run"`
	Step string `json:"step"`
	PID  int    `json:"pid"`
}

// recordE2EHolder writes who holds lock into it. It is only for people, so
// failing to is ignored.
func recordE2EHolder(lock *os.File, step string) {
	run := os.Getenv("COMMIT_QUEUE_RUN")
	if run == "" {
		if dir, err := os.Getwd(); err == nil {
			run = filepath.Base(dir)
		}
	}
	data, err := json.Marshal(e2eHolder{Run: run, Step: shownAs(step), PID: os.Getpid()})
	if err != nil {
		return
	}
	if lock.Truncate(0) == nil {
		_, _ = lock.WriteAt(data, 0)
	}
}

// e2eHolders names who holds paths, such as "crm-reach (iOS), sheets (portal)".
// A holder that wrote nothing, as one from an older version, is "another run".
func e2eHolders(paths []string) string {
	var named []string
	unnamed := 0
	for _, path := range paths {
		var holder e2eHolder
		data, err := os.ReadFile(path)
		if err != nil || json.Unmarshal(data, &holder) != nil || holder.Run == "" || !commitqueue.ProcessAlive(holder.PID) {
			unnamed++
			continue
		}
		suite := strings.TrimPrefix(holder.Step, e2eCheckName+" ")
		if suite != "" {
			suite = " (" + suite + ")"
		}
		named = append(named, holder.Run+suite)
	}
	slices.Sort(named)
	switch {
	case unnamed == 1:
		named = append(named, "another run")
	case unnamed > 1:
		named = append(named, strconv.Itoa(unnamed)+" other runs")
	}
	return strings.Join(named, ", ")
}
