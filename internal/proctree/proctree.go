// Package proctree ends processes with everything they started.
//
// What counts as started by a process is decided by two facts the system
// keeps, never by name:
//
//   - Descent: its children, theirs, and so on, also those that lead a process
//     group or session of their own, as a dev server or a browser may.
//   - Process groups made inside that tree: a process whose parent has ended
//     is adopted by init, but stays in the group it was started in.
//
// A process that has left both, as a shared daemon does on purpose (its parent
// ends and it leads a session of its own), is not touched.
package proctree

import "time"

// process is one row of the process table.
type process struct {
	pid, ppid, pgid int
	// started tells a process from a later one the system gave its pid.
	started string
	// gone is true for one that has ended and waits to be collected.
	gone bool
}

// pollEvery is how often End looks whether the processes are gone. Each look
// runs one ps, one at a time.
const pollEvery = 200 * time.Millisecond

// lookup finds the processes of one table that belong to some roots.
type lookup struct {
	byPID    map[int]process
	children map[int][]process
	members  map[int][]process // by process group
	keep     map[int]bool
	isRoot   map[int]bool
	seen     map[int]bool
	out      []process
}

// tree returns those of roots that exist and everything they started, parents
// before children, leaving out keep and what is under it.
func tree(table []process, roots []int, keep map[int]bool) []process {
	l := &lookup{
		byPID: map[int]process{}, children: map[int][]process{}, members: map[int][]process{},
		keep: keep, isRoot: map[int]bool{}, seen: map[int]bool{},
	}
	for _, p := range table {
		l.byPID[p.pid] = p
		l.children[p.ppid] = append(l.children[p.ppid], p)
		l.members[p.pgid] = append(l.members[p.pgid], p)
	}
	var start []process
	var groups []int
	for _, root := range roots {
		l.isRoot[root] = true
		p, exists := l.byPID[root]
		if exists {
			start = append(start, p)
		}
		// A root that has ended still names its own group: the system gives no
		// process the id of a group that has members.
		if !exists || (p.gone && p.pgid == root) {
			groups = append(groups, root)
		}
	}
	l.descend(start)
	l.addGroups(groups)
	return l.out
}

// descend adds each of queue and everything under it.
func (l *lookup) descend(queue []process) {
	for len(queue) > 0 {
		p := queue[0]
		queue = queue[1:]
		if l.seen[p.pid] || l.keep[p.pid] || p.gone {
			continue
		}
		l.seen[p.pid] = true
		l.out = append(l.out, p)
		queue = append(queue, l.children[p.pid]...)
	}
}

// addGroups adds the members of groups, and of every group a process of the
// tree leads, which only that process can have made. The group a root was
// merely started in is its caller's, and stays out.
func (l *lookup) addGroups(groups []int) {
	done := map[int]bool{}
	for next := 0; ; {
		for ; next < len(l.out); next++ {
			if p := l.out[next]; p.pid == p.pgid {
				groups = append(groups, p.pgid)
			}
		}
		if len(groups) == 0 {
			return
		}
		group := groups[0]
		groups = groups[1:]
		if done[group] {
			continue
		}
		done[group] = true
		var found []process
		for _, p := range l.members[group] {
			if !l.underKept(p) {
				found = append(found, p)
			}
		}
		l.descend(found)
	}
}

// underKept reports whether p is kept, or was started by something kept with
// no root or member of the tree in between.
func (l *lookup) underKept(p process) bool {
	visited := map[int]bool{}
	for !visited[p.pid] {
		if l.keep[p.pid] {
			return true
		}
		if l.seen[p.pid] || l.isRoot[p.pid] {
			return false
		}
		visited[p.pid] = true
		parent, ok := l.byPID[p.ppid]
		if !ok {
			return false
		}
		p = parent
	}
	return false
}

// alive returns the processes of known that table still holds: same pid, same
// start, not ended.
func alive(table []process, known []process) []process {
	now := map[int]process{}
	for _, p := range table {
		now[p.pid] = p
	}
	var out []process
	for _, p := range known {
		if q, ok := now[p.pid]; ok && !q.gone && q.started == p.started {
			out = append(out, p)
		}
	}
	return out
}

func pids(processes []process) []int {
	out := make([]int, 0, len(processes))
	for _, p := range processes {
		out = append(out, p.pid)
	}
	return out
}
