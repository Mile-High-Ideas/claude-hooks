package workerpool

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// libCmd runs body under bash after the worker library, as a runner script
// sent behind `commit-queue worker lib` runs.
func libCmd(t *testing.T, body string, env ...string) *exec.Cmd {
	t.Helper()
	cmd := exec.Command("bash", "-c", Lib+"\n"+body)
	cmd.Env = append(os.Environ(), append([]string{"WORKER_POLL_SECONDS=0.05"}, env...)...)
	return cmd
}

func runLib(t *testing.T, body string, env ...string) string {
	t.Helper()
	out, err := libCmd(t, body, env...).CombinedOutput()
	if err != nil {
		t.Fatalf("bash: %v\n%s", err, out)
	}
	return strings.TrimSpace(string(out))
}

func writePID(t *testing.T, lockDir string, pid int) {
	t.Helper()
	if err := os.MkdirAll(lockDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(lockDir, "pid"), []byte(strconv.Itoa(pid)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestAcquireTakesTheLowestFreeSlotAndTheTrapReleasesIt(t *testing.T) {
	root := filepath.Join(t.TempDir(), "precommit")
	writePID(t, filepath.Join(root, "slot-1.lock"), os.Getpid())

	out := runLib(t, `trap worker_release_slot EXIT; worker_acquire_slot "$ROOT" 3; echo "slot=$WORKER_SLOT lock=$WORKER_LOCK"; cat "$WORKER_LOCK/pid" >/dev/null && echo pid-ok`, "ROOT="+root)
	real, _ := filepath.EvalSymlinks(root)
	if !strings.Contains(out, "slot=2 lock="+real+"/slot-2.lock") || !strings.Contains(out, "pid-ok") {
		t.Errorf("output = %q, want slot 2 under the absolute root", out)
	}
	if _, err := os.Stat(filepath.Join(root, "slot-2.lock")); !os.IsNotExist(err) {
		t.Errorf("slot-2.lock still there after the run exited: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "slot-1.lock")); err != nil {
		t.Errorf("a live run's slot-1.lock was removed: %v", err)
	}
}

func TestAcquireTakesOverADeadOwnersLock(t *testing.T) {
	root := t.TempDir()
	writePID(t, filepath.Join(root, "slot-1.lock"), deadPID(t))
	out := runLib(t, `worker_acquire_slot "$ROOT" 1; echo "slot=$WORKER_SLOT"`, "ROOT="+root)
	if out != "slot=1" {
		t.Errorf("output = %q, want slot=1 taken over from the dead owner", out)
	}
}

func TestAcquireWaitsWhileEverySlotIsHeld(t *testing.T) {
	root := t.TempDir()
	holder := exec.Command("sleep", "30")
	if err := holder.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = holder.Process.Kill(); _ = holder.Wait() })
	writePID(t, filepath.Join(root, "slot-1.lock"), holder.Process.Pid)

	cmd := libCmd(t, `worker_acquire_slot "$ROOT" 1; echo "slot=$WORKER_SLOT"`, "ROOT="+root)
	var out strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if !strings.Contains(out.String(), "all 1 slots are busy") || strings.Contains(out.String(), "slot=") {
		t.Errorf("while held: output = %q, want it waiting", out.String())
	}
	_ = holder.Process.Kill()
	_ = holder.Wait()
	if err := cmd.Wait(); err != nil {
		t.Fatalf("waiter: %v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "slot=1") {
		t.Errorf("output = %q, want slot 1 once its holder exited", out.String())
	}
}

// Two runs that both see the same dead owner must not both take the slot.
func TestTakeoverRaceHasOneWinner(t *testing.T) {
	assertOneWinner(t)
}

// GitHub's ubuntu runners have a mkdir that reported success to both runs
// of this race for the same new directory, and both took the slot. The
// claim must not depend on mkdir: here mkdir never fails on an existing
// directory, and there is still one winner.
func TestTakeoverRaceHasOneWinnerWhenMkdirIsNotExclusive(t *testing.T) {
	bin := t.TempDir()
	real, err := exec.LookPath("mkdir")
	if err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/bash\nargs=()\nfor a in \"$@\"; do [ \"$a\" = -p ] || args+=(\"$a\"); done\nexec " + real + " -p \"${args[@]}\"\n"
	if err := os.WriteFile(filepath.Join(bin, "mkdir"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	assertOneWinner(t, "PATH="+bin+":"+os.Getenv("PATH"))
}

// assertOneWinner starts two runs at a slot whose owner is dead, with the
// takeover window widened, and fails unless one held it after the other.
func assertOneWinner(t *testing.T, extraEnv ...string) {
	t.Helper()
	root := t.TempDir()
	writePID(t, filepath.Join(root, "slot-1.lock"), deadPID(t))
	journal := filepath.Join(t.TempDir(), "journal")
	traces := t.TempDir()
	body := `exec 9>"$TRACES/$$"; BASH_XTRACEFD=9; PS4='+ $EPOCHREALTIME '; set -x
trap worker_release_slot EXIT; worker_acquire_slot "$ROOT" 1; echo "start $$" >>"$JOURNAL"; sleep 0.3; echo "end $$" >>"$JOURNAL"`
	env := append([]string{"ROOT=" + root, "JOURNAL=" + journal, "TRACES=" + traces, "WORKER_TEST_TAKEOVER_DELAY=0.2"}, extraEnv...)
	a, b := libCmd(t, body, env...), libCmd(t, body, env...)
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	if err := b.Start(); err != nil {
		t.Fatal(err)
	}
	if err := a.Wait(); err != nil {
		t.Fatal(err)
	}
	if err := b.Wait(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(journal)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 4 {
		t.Fatalf("journal = %q, want two runs", lines)
	}
	for i := 0; i < 4; i += 2 {
		start, end := strings.TrimPrefix(lines[i], "start "), strings.TrimPrefix(lines[i+1], "end ")
		if !strings.HasPrefix(lines[i], "start ") || start != end {
			entries, _ := os.ReadDir(traces)
			for _, e := range entries {
				trace, _ := os.ReadFile(filepath.Join(traces, e.Name()))
				t.Logf("trace of %s:\n%s", e.Name(), trace)
			}
			t.Fatalf("journal = %q: the two runs held the slot at once", lines)
		}
	}
}

func TestApplySlotLimits(t *testing.T) {
	cases := []struct {
		name, cpus, slots, preset, want string
	}{
		{"two slots on 14 CPUs", "14", "2", "", "7 3 3 3"},
		{"one slot", "8", "1", "", "8 4 4 4"},
		{"more slots than CPUs", "2", "4", "", "1 1 1 1"},
		{"a value set on the worker wins", "14", "2", "JEST_MAX_WORKERS=5", "7 3 5 3"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body := `worker_cpus() { echo "$CPUS"; }
worker_apply_slot_limits "$SLOTS" >/dev/null
echo "$GOMAXPROCS $VITEST_MAX_WORKERS $JEST_MAX_WORKERS $E2E_WORKERS"`
			env := []string{"CPUS=" + tc.cpus, "SLOTS=" + tc.slots, "GOMAXPROCS=", "VITEST_MAX_WORKERS=", "JEST_MAX_WORKERS=", "E2E_WORKERS="}
			if tc.preset != "" {
				env = append(env, tc.preset)
			}
			if got := runLib(t, body, env...); got != tc.want {
				t.Errorf("limits = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestWorkerCPUsIsANumber(t *testing.T) {
	n, err := strconv.Atoi(runLib(t, `worker_cpus`))
	if err != nil || n < 1 {
		t.Errorf("worker_cpus = %d, %v; want a positive count", n, err)
	}
}

// startIn runs `sleep` with its working directory in dir, the way a check's
// leftover server sits in a slot's checkout.
func startIn(t *testing.T, dir string) *exec.Cmd {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sleep", "30")
	cmd.Dir = dir
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	return cmd
}

// exitedWithin reports whether cmd exits within d.
func exitedWithin(cmd *exec.Cmd, d time.Duration) bool {
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(done)
	}()
	select {
	case <-done:
		return true
	case <-time.After(d):
		return false
	}
}

// The sweep reads real working directories (/proc on Linux, lsof on macOS);
// only the process list is narrowed to the test's own processes.
func TestSweepStopsOnlyProcessesNoLiveRunOwns(t *testing.T) {
	root := t.TempDir()
	ownSlot := startIn(t, filepath.Join(root, "slot-1", "repo"))
	liveSlot := startIn(t, filepath.Join(root, "slot-2", "repo", "packages"))
	deadSlot := startIn(t, filepath.Join(root, "slot-3", "repo"))
	freeSlot := startIn(t, filepath.Join(root, "slot-4", "other-repo"))
	outside := startIn(t, filepath.Join(t.TempDir(), "elsewhere"))
	writePID(t, filepath.Join(root, "slot-2.lock"), os.Getpid())
	writePID(t, filepath.Join(root, "slot-3.lock"), deadPID(t))

	pids := []string{}
	for _, c := range []*exec.Cmd{ownSlot, liveSlot, deadSlot, freeSlot, outside} {
		pids = append(pids, strconv.Itoa(c.Process.Pid))
	}
	body := `worker_pids_matching() { echo "$PIDS"; }
WORKER_SLOT=1
worker_sweep_stale "$ROOT" sleep`
	out := runLib(t, body, "ROOT="+root, "PIDS="+strings.Join(pids, " "))
	if !strings.Contains(out, "stopped 3 process(es)") {
		t.Errorf("sweep output = %q, want 3 stopped", out)
	}
	for name, c := range map[string]*exec.Cmd{"own slot": ownSlot, "dead run's slot": deadSlot, "free slot": freeSlot} {
		if !exitedWithin(c, 2*time.Second) {
			t.Errorf("%s: process still running", name)
		}
	}
	for name, c := range map[string]*exec.Cmd{"live run's slot": liveSlot, "outside the root": outside} {
		if err := c.Process.Signal(syscall.Signal(0)); err != nil {
			t.Errorf("%s: process was stopped: %v", name, err)
		}
	}
}

func TestSweepWithNoRootDoesNothing(t *testing.T) {
	out := runLib(t, `worker_sweep_stale "$ROOT" sleep; echo "status=$?"`, "ROOT="+filepath.Join(t.TempDir(), "missing"))
	if out != "status=0" {
		t.Errorf("output = %q, want a quiet success", out)
	}
}

func TestUseControlGivesTheSlotItsOwnControlFile(t *testing.T) {
	root := filepath.Join(t.TempDir(), "precommit")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(root, "slot-1.control.json")
	if err := os.WriteFile(stale, []byte(`{"skip":["Lint"]}`), 0o644); err != nil {
		t.Fatal(err)
	}

	out := runLib(t, `trap worker_release_slot EXIT
worker_use_control && echo "used without a slot"
worker_acquire_slot "$ROOT" 2
worker_use_control
echo "env=$COMMIT_QUEUE_CONTROL"
[ -e "$COMMIT_QUEUE_CONTROL" ] && echo "stale file kept"
echo '{"skip":["Tests web"]}' > "$COMMIT_QUEUE_CONTROL"
bash -c 'echo "child sees $COMMIT_QUEUE_CONTROL"'`, "ROOT="+root)

	real, _ := filepath.EvalSymlinks(root)
	want := real + "/slot-1.control.json"
	for _, line := range []string{"[worker] control file: " + want, "env=" + want, "child sees " + want} {
		if !strings.Contains(out, line) {
			t.Errorf("output lacks %q:\n%s", line, out)
		}
	}
	for _, bad := range []string{"used without a slot", "stale file kept"} {
		if strings.Contains(out, bad) {
			t.Errorf("output says %q:\n%s", bad, out)
		}
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Errorf("the control file outlived the run: %v", err)
	}
}
