//go:build !windows

package proctree

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Every loop here has a limit, and none starts more than one ps at a time.
const (
	// psTimeout is how long one look at the process table may take.
	psTimeout = 10 * time.Second
	// freezeRounds is how often freeze looks for processes it has not frozen.
	freezeRounds = 20
	// killRounds is how often End sends SIGKILL to what is still there.
	killRounds = 20
)

// system is what End does to the machine; tests replace it.
type system struct {
	table  func() ([]process, error)
	signal func(pid int, sig syscall.Signal) error
	sleep  func(time.Duration)
	now    func() time.Time
}

var machine = system{table: readTable, signal: syscall.Kill, sleep: time.Sleep, now: time.Now}

// readTable reads the process table with ps, which macOS and Linux both have,
// leaving out that ps itself. Start times are in UTC, so they stay the same
// when the clock's zone changes.
func readTable() ([]process, error) {
	ctx, cancel := context.WithTimeout(context.Background(), psTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ps", "-A", "-o", "pid=", "-o", "ppid=", "-o", "pgid=", "-o", "stat=", "-o", "lstart=")
	cmd.Env = append(os.Environ(), "LC_ALL=C", "TZ=UTC")
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("read the process table: %w", err)
	}
	table := parseTable(string(out), cmd.Process.Pid)
	if len(table) == 0 {
		return nil, fmt.Errorf("read the process table: ps listed nothing")
	}
	return table, nil
}

func parseTable(out string, ps int) []process {
	var table []process
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 5 {
			continue
		}
		pid, err1 := strconv.Atoi(fields[0])
		ppid, err2 := strconv.Atoi(fields[1])
		pgid, err3 := strconv.Atoi(fields[2])
		if err1 != nil || err2 != nil || err3 != nil || pid == ps {
			continue
		}
		table = append(table, process{
			pid: pid, ppid: ppid, pgid: pgid,
			gone:    strings.HasPrefix(fields[3], "Z"),
			started: strings.Join(fields[4:], " "),
		})
	}
	return table
}

// End ends each of roots and everything it started (see the package comment):
// SIGTERM, then SIGKILL to what is left after grace. It returns once they are
// gone, or when killRounds of SIGKILL did not end them. keep, and what is under
// it, is left alone; the calling process always is.
//
// The processes are frozen while they are looked up, parents first, so none of
// them can start one that is missed, or end and hand one to init. Every one
// that was frozen is let go again, whatever went wrong in between. What a
// process starts after its SIGTERM, to clean up, is left to finish unless a
// process that needed SIGKILL started it.
func End(roots []int, grace time.Duration, keep ...int) {
	machine.end(roots, grace, keep)
}

func (m system) end(roots []int, grace time.Duration, keep []int) {
	kept := map[int]bool{os.Getpid(): true}
	for _, pid := range keep {
		kept[pid] = true
	}
	// 0 and 1, and a negative number, mean something else to kill(2).
	var valid []int
	for _, root := range roots {
		if root > 1 && !kept[root] {
			valid = append(valid, root)
		}
	}
	deadline := m.now().Add(grace)
	known, err := m.freeze(valid, nil, kept)
	m.signalAll(known, syscall.SIGTERM)
	m.signalAll(known, syscall.SIGCONT)
	if err != nil && len(known) == 0 {
		// Nothing could be looked up. The roots themselves were started by the
		// caller, so they at least are told.
		for _, root := range valid {
			_ = m.signal(root, syscall.SIGTERM)
		}
	}
	for len(known) > 0 && m.now().Before(deadline) {
		m.sleep(pollEvery)
		known = m.stillAlive(known)
	}
	for round := 0; len(known) > 0 && round < killRounds; round++ {
		left, _ := m.freeze(nil, known, kept)
		m.signalAll(left, syscall.SIGKILL)
		// SIGKILL ends a frozen process too; this is for one it could not reach.
		m.signalAll(left, syscall.SIGCONT)
		m.sleep(pollEvery)
		known = m.stillAlive(left)
	}
}

// EndGroup ends what is left in the process group of leader, a process the
// caller started as the leader of its own group and has already waited for: a
// helper that outlived the suite it was started for. A process that moved to a
// group or session of its own, to live on, is not in it.
func EndGroup(leader int, grace time.Duration) {
	machine.endGroup(leader, grace)
}

func (m system) endGroup(leader int, grace time.Duration) {
	table, err := m.table()
	if err != nil {
		return
	}
	left := false
	for _, p := range table {
		if p.pid == leader && !p.gone {
			// The caller's process has ended, so this is another one with its
			// pid, and the group is that one's.
			return
		}
		left = left || (p.pgid == leader && !p.gone)
	}
	if left {
		m.end([]int{leader}, grace, nil)
	}
}

// stillAlive is alive against the table now, or all of known when the table
// cannot be read: not knowing is no reason to stop looking.
func (m system) stillAlive(known []process) []process {
	table, err := m.table()
	if err != nil {
		return known
	}
	return alive(table, known)
}

// freeze stops everything under roots and known until a look finds nothing
// new, and returns all of it. On an error it returns what it has frozen so far,
// which the caller must signal or let go. A process of known, or one frozen in
// an earlier look, is followed only while it is still the same one.
func (m system) freeze(roots []int, known []process, keep map[int]bool) ([]process, error) {
	found := map[int]process{}
	var order []int
	add := func(p process) {
		if _, ok := found[p.pid]; !ok {
			order = append(order, p.pid)
		}
		found[p.pid] = p
	}
	list := func() []process {
		out := make([]process, 0, len(order))
		for _, pid := range order {
			out = append(out, found[pid])
		}
		return out
	}
	frozen := map[int]bool{}
	for _, p := range known {
		add(p)
	}
	for round := 0; round < freezeRounds; round++ {
		table, err := m.table()
		if err != nil {
			return list(), err
		}
		progress := false
		for _, p := range tree(table, append(pids(alive(table, list())), roots...), keep) {
			if earlier, ok := found[p.pid]; ok && earlier.started != p.started {
				continue
			}
			add(p)
			if !frozen[p.pid] {
				frozen[p.pid] = true
				progress = m.signal(p.pid, syscall.SIGSTOP) == nil || progress
			}
		}
		if !progress {
			break
		}
	}
	return list(), nil
}

func (m system) signalAll(processes []process, sig syscall.Signal) {
	for _, p := range processes {
		_ = m.signal(p.pid, sig)
	}
}

// Started is when process pid started, or "" when there is none. Together with
// the pid it names one process, whatever the system does with the pid later.
// An error means it could not be looked up, which says nothing about pid.
func Started(pid int) (string, error) {
	table, err := machine.table()
	if err != nil {
		return "", err
	}
	for _, p := range table {
		if p.pid == pid && !p.gone {
			return p.started, nil
		}
	}
	return "", nil
}

// Children lists the processes pid started that are running; none when they
// cannot be looked up.
func Children(pid int) []int {
	table, err := machine.table()
	if err != nil {
		return nil
	}
	var out []int
	for _, p := range table {
		if p.ppid == pid && !p.gone {
			out = append(out, p.pid)
		}
	}
	return out
}
