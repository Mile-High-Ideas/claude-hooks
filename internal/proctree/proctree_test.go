//go:build !windows

package proctree

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestTree(t *testing.T) {
	table := []process{
		{pid: 1}, {pid: 5, ppid: 1, pgid: 5}, // the shell everything below was started from
		{pid: 10, ppid: 5, pgid: 10}, {pid: 11, ppid: 10, pgid: 10}, {pid: 12, ppid: 11, pgid: 10}, {pid: 13, ppid: 10, pgid: 10, gone: true},
		{pid: 14, ppid: 10, pgid: 14}, {pid: 15, ppid: 14, pgid: 14},
		{pid: 16, ppid: 1, pgid: 14},                              // its parent ended; still in 14's group
		{pid: 17, ppid: 1, pgid: 17},                              // a daemon: no parent, a group of its own
		{pid: 20, ppid: 5, pgid: 5}, {pid: 21, ppid: 20, pgid: 5}, // in the caller's group
		{pid: 31, ppid: 1, pgid: 30}, // the leader of its group, 30, has ended
		{pid: 40, ppid: 5, pgid: 40, gone: true}, {pid: 41, ppid: 1, pgid: 40},
	}
	tests := []struct {
		name  string
		roots []int
		keep  map[int]bool
		want  string
	}{
		{"everything under a root and in the groups made there, and no daemon", []int{10}, nil, "10 11 14 12 15 16"},
		{"what is kept, with what is under it", []int{10}, map[int]bool{14: true}, "10 11 12"},
		{"a kept process in a group of the tree", []int{14}, map[int]bool{16: true}, "14 15"},
		{"a kept caller does not shield its own roots", []int{10}, map[int]bool{5: true}, "10 11 14 12 15 16"},
		{"a root that does not exist", []int{99}, nil, ""},
		{"a root under another root is listed once", []int{10, 11}, nil, "10 11 14 12 15 16"},
		{"a root in its caller's group leaves that group alone", []int{20}, nil, "20 21"},
		{"a root that has ended leaves its group", []int{30}, nil, "31"},
		{"a root that has ended but was not collected", []int{40}, nil, "41"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []string
			for _, pid := range pids(tree(table, tt.roots, tt.keep)) {
				got = append(got, strconv.Itoa(pid))
			}
			if strings.Join(got, " ") != tt.want {
				t.Errorf("got %v, want %s", got, tt.want)
			}
		})
	}
}

func TestAliveKnowsAReusedPid(t *testing.T) {
	known := []process{{pid: 5, started: "noon"}, {pid: 6, started: "noon"}, {pid: 7, started: "noon"}}
	table := []process{{pid: 5, started: "one"}, {pid: 6, started: "noon"}, {pid: 7, started: "noon", gone: true}}
	if got := alive(table, known); len(got) != 1 || got[0].pid != 6 {
		t.Errorf("alive = %+v, want only 6", got)
	}
}

// fakeMachine is a process table that End's signals change. Nothing real runs.
type fakeMachine struct {
	table    []process
	failing  func(look int) bool
	looks    int
	stubborn map[int]bool
	frozen   map[int]bool
	sent     []string
	clock    time.Time
	onLook   func(m *fakeMachine)
}

func (f *fakeMachine) system() system {
	f.frozen = map[int]bool{}
	return system{
		table: func() ([]process, error) {
			f.looks++
			if f.failing != nil && f.failing(f.looks) {
				return nil, errors.New("ps: fork: resource temporarily unavailable")
			}
			if f.onLook != nil {
				f.onLook(f)
			}
			return append([]process(nil), f.table...), nil
		},
		signal: func(pid int, sig syscall.Signal) error {
			f.sent = append(f.sent, fmt.Sprintf("%d:%d", pid, sig))
			at := slices.IndexFunc(f.table, func(p process) bool { return p.pid == pid })
			if at < 0 {
				return syscall.ESRCH
			}
			switch {
			case sig == syscall.SIGSTOP:
				f.frozen[pid] = true
			case sig == syscall.SIGCONT:
				delete(f.frozen, pid)
			case sig == syscall.SIGKILL, sig == syscall.SIGTERM && !f.stubborn[pid]:
				f.table = append(f.table[:at:at], f.table[at+1:]...)
				delete(f.frozen, pid)
			}
			return nil
		},
		sleep: func(d time.Duration) { f.clock = f.clock.Add(d) },
		now:   func() time.Time { return f.clock },
	}
}

func (f *fakeMachine) signalled(pid int) bool {
	return slices.ContainsFunc(f.sent, func(s string) bool { return strings.HasPrefix(s, strconv.Itoa(pid)+":") })
}

func TestEndAlwaysLetsGoOfWhatItFroze(t *testing.T) {
	for failFrom := 1; failFrom <= 12; failFrom++ {
		for _, forGood := range []bool{false, true} {
			f := &fakeMachine{
				table:    []process{{pid: 10, ppid: 1, pgid: 10}, {pid: 11, ppid: 10, pgid: 10}, {pid: 12, ppid: 11, pgid: 12}, {pid: 90, ppid: 1, pgid: 90}},
				stubborn: map[int]bool{11: true},
				failing:  func(look int) bool { return look == failFrom || (forGood && look > failFrom) },
			}
			f.system().end([]int{10}, time.Second, nil)
			if len(f.frozen) != 0 {
				t.Errorf("ps failing at look %d (for good: %v) left %v frozen", failFrom, forGood, f.frozen)
			}
			if f.signalled(90) {
				t.Errorf("ps failing at look %d: a process outside the tree was signalled", failFrom)
			}
			if !f.signalled(10) {
				t.Errorf("ps failing at look %d: the root was never told to end", failFrom)
			}
			if !forGood && failFrom > 1 && len(f.table) != 1 {
				t.Errorf("one failed look, at %d, left %v running", failFrom, f.table)
			}
		}
	}
}

// Processes that keep appearing, and one no signal ends, must not keep End
// going for ever.
func TestEndGivesUpInTheEnd(t *testing.T) {
	next := 1000
	f := &fakeMachine{
		table: []process{{pid: 10, ppid: 1, pgid: 10}},
		onLook: func(f *fakeMachine) {
			f.table = append(f.table, process{pid: next, ppid: 10, pgid: 10})
			next++
		},
	}
	s := f.system()
	s.signal = func(int, syscall.Signal) error { return nil }
	s.end([]int{10}, time.Second, nil)
	if limit := freezeRounds + 10 + killRounds*(freezeRounds+1); f.looks > limit {
		t.Errorf("looked %d times, want at most %d", f.looks, limit)
	}
}

func TestEndNeverSignalsAReusedPid(t *testing.T) {
	f := &fakeMachine{
		table:    []process{{pid: 10, ppid: 1, pgid: 10, started: "noon"}, {pid: 11, ppid: 10, pgid: 10, started: "noon"}},
		stubborn: map[int]bool{11: true},
	}
	f.onLook = func(f *fakeMachine) {
		// Once 11 was told to end, it does, and another program gets its pid.
		if f.looks == 4 {
			f.sent = nil
			f.table = []process{{pid: 11, ppid: 1, pgid: 11, started: "one"}}
		}
	}
	f.system().end([]int{10}, time.Second, nil)
	if f.signalled(11) {
		t.Errorf("signalled the new owner of a pid: %v", f.sent)
	}
}

func TestEndGroupEndsOnlyWhatALeaderLeft(t *testing.T) {
	table := func() []process {
		return []process{
			{pid: 11, ppid: 1, pgid: 10}, {pid: 12, ppid: 11, pgid: 10}, // left by 10, which has ended
			{pid: 13, ppid: 1, pgid: 13},                                // detached on purpose
			{pid: 20, ppid: 1, pgid: 20}, {pid: 21, ppid: 20, pgid: 20}, // another program that got pid 20
		}
	}
	f := &fakeMachine{table: table()}
	f.system().endGroup(10, time.Second)
	if len(f.table) != 3 || f.signalled(13) || f.signalled(20) || len(f.frozen) != 0 {
		t.Errorf("left %+v after %v", f.table, f.sent)
	}
	for _, leader := range []int{20, 99} {
		f := &fakeMachine{table: table()}
		if f.system().endGroup(leader, time.Second); len(f.sent) != 0 {
			t.Errorf("leader %d: sent %v", leader, f.sent)
		}
	}
}

func TestEndRefusesWhatIsNoProcess(t *testing.T) {
	f := &fakeMachine{table: []process{{pid: 1}, {pid: 10, ppid: 1, pgid: 10}}}
	f.system().end([]int{0, 1, -1, os.Getpid()}, time.Second, nil)
	if len(f.sent) != 0 {
		t.Errorf("sent %v", f.sent)
	}
}

func TestParseTableLeavesOutItsOwnPs(t *testing.T) {
	got := parseTable("  10     1    10 Ss   Tue Dec 22 09:00:00 2026\n  11    10    10 Z    Tue Dec 22 09:00:01 2026\n 12 10 10 R Tue Dec 22 09:00:02 2026\nnonsense\n", 12)
	want := []process{
		{pid: 10, ppid: 1, pgid: 10, started: "Tue Dec 22 09:00:00 2026"},
		{pid: 11, ppid: 10, pgid: 10, started: "Tue Dec 22 09:00:01 2026", gone: true},
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// start runs script, which writes the pids it starts to $PIDS, until it has
// written want of them, and returns its own pid and theirs.
func start(t *testing.T, script string, want int) (int, []int) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "pids")
	cmd := exec.Command("sh", "-c", script)
	cmd.Env = append(os.Environ(), "PIDS="+file)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { _ = cmd.Wait() }()
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	pids := waitForPids(t, file, want)
	t.Cleanup(func() {
		for _, pid := range pids {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	})
	return cmd.Process.Pid, pids
}

// waitForPids waits until file lists want process ids.
func waitForPids(t *testing.T, file string, want int) []int {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		data, _ := os.ReadFile(file)
		var pids []int
		for _, field := range strings.Fields(string(data)) {
			if pid, err := strconv.Atoi(field); err == nil {
				pids = append(pids, pid)
			}
		}
		if len(pids) >= want {
			return pids
		}
		if time.Now().After(deadline) {
			t.Fatalf("only %d of %d processes started", len(pids), want)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func running(pid int) bool { return syscall.Kill(pid, 0) == nil }

const ownSession = `perl -e 'use POSIX; setsid(); $SIG{TERM} = "IGNORE" if $ENV{STUBBORN}; open F, ">>", $ENV{PIDS}; print F "$$\n"; close F; sleep 300' &`

func TestEndReachesOtherSessions(t *testing.T) {
	root, children := start(t, "sleep 300 & echo $! >> $PIDS; "+ownSession+" wait", 2)
	End([]int{root}, 5*time.Second)
	for _, pid := range append(children, root) {
		if running(pid) {
			t.Errorf("%d is still running", pid)
		}
	}
}

// A leftover whose parent ended is init's child, but still in the group.
func TestEndReachesAnOrphanInTheGroup(t *testing.T) {
	file := filepath.Join(t.TempDir(), "pids")
	cmd := exec.Command("sh", "-c", `(sleep 300 & echo $! >> "$PIDS") ; echo $$ >> "$PIDS"; exec sleep 300`)
	cmd.Env = append(os.Environ(), "PIDS="+file)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { _ = cmd.Wait() }()
	t.Cleanup(func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) })
	started := waitForPids(t, file, 2)
	End([]int{cmd.Process.Pid}, 5*time.Second)
	for _, pid := range started {
		if running(pid) {
			t.Errorf("%d is still running", pid)
		}
	}
}

func TestEndLetsAProcessCleanUpThenForces(t *testing.T) {
	note := filepath.Join(t.TempDir(), "note")
	t.Setenv("NOTE", note)
	t.Setenv("STUBBORN", "1")
	root, children := start(t, `trap 'echo tidy > "$NOTE"; exit 0' TERM; `+ownSession+" echo $$ >> $PIDS; while :; do sleep 0.1; done", 2)
	begun := time.Now()
	End([]int{root}, time.Second)
	if _, err := os.Stat(note); err != nil {
		t.Error("the process had no chance to clean up")
	}
	if took := time.Since(begun); took < time.Second {
		t.Errorf("forced after %s, before the grace period ended", took)
	}
	for _, pid := range children {
		if running(pid) {
			t.Errorf("%d ignored SIGTERM and was not forced", pid)
		}
	}
}

func TestEndLeavesTheRestAlone(t *testing.T) {
	kept, _ := start(t, "echo $$ >> $PIDS; exec sleep 300", 1)
	adoptee := filepath.Join(t.TempDir(), "adopted")
	t.Setenv("ADOPTED", adoptee)
	// A daemon: its parent ends, so it belongs to init, not to the tree.
	root, _ := start(t, `(perl -e 'use POSIX; setsid(); open F, ">", $ENV{ADOPTED}; print F $$; close F; sleep 300' &) ; sleep 0.5; echo $$ >> $PIDS; exec sleep 300`, 1)
	data, _ := os.ReadFile(adoptee)
	daemon, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = syscall.Kill(daemon, syscall.SIGKILL) })

	End([]int{root}, time.Second)

	if running(root) {
		t.Error("the root is still running")
	}
	if !running(kept) || !running(daemon) {
		t.Errorf("ended a process outside the tree (other: %v, daemon: %v)", running(kept), running(daemon))
	}
}
