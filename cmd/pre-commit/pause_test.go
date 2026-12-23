//go:build !windows

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/milehighideas/claude-hooks/internal/commitqueue"
)

// usePause points the package's step control at a control file and returns
// a func that pauses (true) or resumes (false) the run through it.
func usePause(t *testing.T) (*stepControl, *bytes.Buffer, func(bool)) {
	t.Helper()
	control, _ := useSteps(t)
	var out bytes.Buffer
	control.pause.out = &out
	set := func(paused bool) {
		t.Helper()
		ctl := commitqueue.RunControl{}
		if paused {
			ctl.PausedAt = time.Now().UnixMilli()
		}
		data, err := json.Marshal(ctl)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(control.path, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(control.resumeAll)
	return control, &out, set
}

// fileSize is the size of path, 0 when it is missing.
func fileSize(path string) int64 {
	info, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return info.Size()
}

func TestPauseFreezesARunningStepAndResumeContinuesIt(t *testing.T) {
	control, out, setPaused := usePause(t)
	ticks := filepath.Join(t.TempDir(), "ticks")
	// A step whose child (not the step itself) does the work, as a test
	// runner's workers do: the pause has to reach the whole tree.
	cmd := exec.Command("sh", "-c", `sh -c 'while :; do echo x >> "$0"; sleep 0.02; done' "$1"; wait`, "sh", ticks)
	done := make(chan error, 1)
	go func() {
		_, err := control.runCaptured("Tests web", cmd)
		done <- err
	}()
	t.Cleanup(func() {
		control.resumeAll()
		control.endCommands([]*exec.Cmd{cmd}, time.Second)
		t.Logf("the step ended: %v", <-done)
	})
	waitFor(t, func() bool { return fileSize(ticks) > 0 })

	setPaused(true)
	control.applyPause()
	time.Sleep(100 * time.Millisecond)
	frozenAt := fileSize(ticks)
	time.Sleep(300 * time.Millisecond)
	if grew := fileSize(ticks) - frozenAt; grew != 0 {
		t.Fatalf("the paused step kept writing (%d more bytes)", grew)
	}
	if !strings.Contains(out.String(), "paused on request") {
		t.Errorf("no pause line in %q", out.String())
	}

	setPaused(false)
	control.applyPause()
	waitFor(t, func() bool { return fileSize(ticks) > frozenAt })
	if !strings.Contains(out.String(), "resumed after") {
		t.Errorf("no resume line in %q", out.String())
	}
	if !control.takeFrozenDuring("Tests web") {
		t.Error("the step frozen mid-run was not recorded")
	}
}

func TestBeginStepWaitsWhilePaused(t *testing.T) {
	_, _, setPaused := usePause(t)
	reportDir = t.TempDir()
	t.Cleanup(func() { reportDir = "" })
	setPaused(true)
	started := make(chan bool, 1)
	go func() {
		var w bytes.Buffer
		started <- beginStep(&w, "Lint")
	}()
	select {
	case <-started:
		t.Fatal("a step started while the run was paused")
	case <-time.After(300 * time.Millisecond):
	}
	setPaused(false)
	select {
	case ok := <-started:
		if !ok {
			t.Error("beginStep returned false for a step not skipped")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the step did not start after the resume")
	}
}

func TestPauseAwareTimeoutLeavesOutPausedTime(t *testing.T) {
	control, _, setPaused := usePause(t)
	finished := make(chan struct{})
	defer close(finished)

	setPaused(true)
	control.applyPause()
	fired := pauseAwareTimeout(finished, 200*time.Millisecond, &waitClock{})
	select {
	case <-fired:
		t.Fatal("the timeout fired while the run was paused")
	case <-time.After(500 * time.Millisecond):
	}
	setPaused(false)
	control.applyPause()
	select {
	case <-fired:
	case <-time.After(2 * time.Second):
		t.Fatal("the timeout never fired after the resume")
	}
}

func TestRunAgainIfPaused(t *testing.T) {
	control, out, _ := usePause(t)
	failOnce := func() func() (string, error) {
		calls := 0
		return func() (string, error) {
			calls++
			if calls == 1 {
				return "first", errors.New("timed out")
			}
			return "second", nil
		}
	}

	control.pause.during["Tests web"] = true
	output, err := control.runAgainIfPaused("Tests web", failOnce())
	if err != nil || !strings.Contains(output, "first") || !strings.Contains(output, "second") {
		t.Errorf("a frozen step that failed: %q, %v; want both runs and a pass", output, err)
	}
	if !strings.Contains(out.String(), "running it again") {
		t.Errorf("no rerun line in %q", out.String())
	}

	if _, err := control.runAgainIfPaused("Tests web", failOnce()); err == nil {
		t.Error("a step not frozen was run again")
	}

	control.pause.during["Tests web"] = true
	calls := 0
	_, err = control.runAgainIfPaused("Tests web", func() (string, error) {
		calls++
		return "", errStepSkipped
	})
	if calls != 1 || !errors.Is(err, errStepSkipped) {
		t.Errorf("a skipped step ran %d times (%v); a skip is never run again", calls, err)
	}
}

// waitFor polls cond for up to two seconds.
func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met in time")
		}
		time.Sleep(20 * time.Millisecond)
	}
}
