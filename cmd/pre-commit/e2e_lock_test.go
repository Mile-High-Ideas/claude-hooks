package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// quickE2ELock makes waiting suites look for a lock often.
func quickE2ELock(t *testing.T) {
	t.Helper()
	poll, justCame := e2eLockPoll, e2eJustCame
	e2eLockPoll, e2eJustCame = 5*time.Millisecond, 0
	t.Cleanup(func() { e2eLockPoll, e2eJustCame = poll, justCame })
}

func waitersIn(t *testing.T, paths []string) int {
	t.Helper()
	entries, err := os.ReadDir(e2eLineDir(paths))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return len(entries)
}

// A slot goes to the suite that has waited longest, not to the one that looks
// first when it frees up.
func TestE2ESlotsAreFirstComeFirstServed(t *testing.T) {
	quickE2ELock(t)
	paths := e2eLockPaths(E2EConfig{LockFile: filepath.Join(t.TempDir(), "e2e.lock"), Slots: 1})
	held, _, err := waitForE2ELock(io.Discard, paths, time.Now().Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}

	const waiting = 5
	got := make(chan int, waiting)
	for i := range waiting {
		go func() {
			lock, _, err := waitForE2ELock(io.Discard, paths, time.Now().Add(20*time.Second))
			if err != nil {
				t.Errorf("waiter %d: %v", i, err)
				got <- -1
				return
			}
			got <- i
			time.Sleep(20 * time.Millisecond)
			_ = lock.Close()
		}()
		for deadline := time.Now().Add(5 * time.Second); waitersIn(t, paths) != i+1; {
			if time.Now().After(deadline) {
				t.Fatalf("waiter %d did not join the line", i)
			}
			time.Sleep(time.Millisecond)
		}
	}
	_ = held.Close()
	for i := range waiting {
		if n := <-got; n != i {
			t.Errorf("slot %d went to waiter %d", i, n)
		}
	}
	if n := waitersIn(t, paths); n != 0 {
		t.Errorf("%d places left in the line, want none", n)
	}
}

// Suites that come together each take a free slot at once.
func TestFreeE2ESlotsAreNotWaitedFor(t *testing.T) {
	useSteps(t)
	const slots = 3
	paths := e2eLockPaths(E2EConfig{LockFile: filepath.Join(t.TempDir(), "e2e.lock"), Slots: slots})
	began := time.Now()
	said := make(chan string, slots)
	for i := range slots {
		go func() {
			var out bytes.Buffer
			lock, _, err := waitForE2ELockUnlessSkipped(&out, paths, time.Now().Add(20*time.Second), fmt.Sprintf("End-to-end tests s%d", i))
			if err != nil {
				t.Errorf("suite %d: %v", i, err)
			} else {
				t.Cleanup(func() { _ = lock.Close() })
			}
			said <- out.String()
		}()
	}
	for range slots {
		if line := <-said; line != "" {
			t.Errorf("said %q with a slot free for each", line)
		}
	}
	if took := time.Since(began); took >= e2eJustCame {
		t.Errorf("took %v to hand out free slots", took)
	}
}

// A process that died while it waited does not hold up the line.
func TestAPlaceLeftBehindIsPassedOver(t *testing.T) {
	quickE2ELock(t)
	paths := []string{filepath.Join(t.TempDir(), "e2e.lock")}
	left := filepath.Join(e2eLineDir(paths), fmt.Sprintf("%020d-1-1", 1))
	writeFile(t, left, "")
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(left, old, old); err != nil {
		t.Fatal(err)
	}
	lock, _, err := waitForE2ELock(io.Discard, paths, time.Now().Add(2*time.Second))
	if err != nil {
		t.Fatalf("held up by a dead waiter: %v", err)
	}
	_ = lock.Close()
	if _, err := os.Stat(left); !os.IsNotExist(err) {
		t.Errorf("the dead waiter's place is still there (%v)", err)
	}
}

// The failure of 2026-12-22 said only which files were held.
func TestAWaitingSuiteNamesWhoHasTheSlots(t *testing.T) {
	quickE2ELock(t)
	useSteps(t)
	paths := e2eLockPaths(E2EConfig{LockFile: filepath.Join(t.TempDir(), "e2e.lock"), Slots: 2})
	t.Setenv("COMMIT_QUEUE_RUN", "sr-245")
	first, _, err := waitForE2ELockUnlessSkipped(io.Discard, paths, time.Now().Add(time.Second), "End-to-end tests portal")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = first.Close() }()
	// One from a version that does not write its name.
	second, err := tryLockFile(paths[1])
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = second.Close() }()

	var out bytes.Buffer
	_, _, err = waitForE2ELockUnlessSkipped(&out, paths, time.Now().Add(100*time.Millisecond), "End-to-end tests mobile")
	const holders = "held by sr-245 (portal), another run"
	if err == nil || !strings.Contains(err.Error(), "waited ") || !strings.Contains(err.Error(), holders) {
		t.Errorf("err = %v, want how long it waited and %q", err, holders)
	}
	if want := "  ⏳ End-to-end tests mobile waits for an e2e slot, " + holders + "\n"; out.String() != want {
		t.Errorf("said %q, want once %q", out.String(), want)
	}
}

// A suite's wait does not come out of the next one's, and is long by default.
func TestE2ELockWait(t *testing.T) {
	if got := e2eLockWait(E2EConfig{}); got != 6*time.Hour {
		t.Errorf("default wait %v, want 6h", got)
	}
	if got := e2eLockWait(E2EConfig{LockWaitSeconds: 90}); got != 90*time.Second {
		t.Errorf("configured wait %v, want 90s", got)
	}
}

func TestTheE2ELineIsSharedByEverySlotCount(t *testing.T) {
	two := e2eLineDir(e2eLockPaths(E2EConfig{LockFile: "/s/e2e.lock", Slots: 2}))
	three := e2eLineDir(e2eLockPaths(E2EConfig{LockFile: "/s/e2e.lock", Slots: 3}))
	single := e2eLineDir(e2eLockPaths(E2EConfig{LockFile: "/s/e2e.lock"}))
	if two != three || two != "/s/e2e-slot-line" || single != "/s/e2e-line" {
		t.Errorf("lines %q, %q and %q", two, three, single)
	}
}
