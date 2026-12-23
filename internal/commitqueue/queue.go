// Package commitqueue limits how many expensive pre-commit runs happen at
// once and hands out the free places strictly in the order callers asked.
//
// State is plain files under one directory, so any process on the machine
// can join the same queue:
//
//	<dir>/queue.lock         held (flock / LockFileEx) while state changes
//	<dir>/tickets/<t>.json   one per waiter, named so they sort by arrival
//	<dir>/slots/slot-<n>.json one per held slot
//	<dir>/slots/remote-<repo>-<name>.json  a run handed off to a remote worker
//
// A waiter only takes a slot when its ticket is among the oldest N, where N
// is the number of free slots, so nobody is overtaken. Tickets and slots
// record the owning process id, and an entry whose process has exited is
// removed, so a crashed caller cannot block the queue.
package commitqueue

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Default settings, used when Options leaves a field zero.
const (
	DefaultSlots      = 2
	DefaultStaleAfter = 60 * time.Minute
	DefaultPoll       = time.Second
)

// Options configures a Queue. Zero fields take the defaults above.
type Options struct {
	// Dir is the state directory shared by every caller of this queue.
	Dir string
	// Slots is how many holders may run at once.
	Slots int
	// StaleAfter is how long a slot may be held before it is reclaimed even
	// though its owner still looks alive (a backstop for a reused pid).
	StaleAfter time.Duration
	// Poll is how often a blocked waiter re-checks for a free slot.
	Poll time.Duration
	// Remotes, when set, lists the remote workers the queue schedules runs
	// onto besides its own Slots. It is read on every grant, so a changed
	// workers file or reachability takes effect at once. With none, every
	// run takes one of the Slots, first come first served.
	Remotes func() []Remote
	// WorkerOf, when set, names the worker a held slot's checks run on
	// while the run keeps this machine's slot (its hook sent them to a
	// worker without handing the slot back), or "" when they run here. The
	// scheduler counts those runs against the worker's slots, so it never
	// sends another run to a worker those already fill.
	WorkerOf func(Slot) string
	// Source is what a change made through this queue is put down to in the
	// run's log, such as "the dashboard".
	Source string
	// Now and ProcessAlive are replaced in tests.
	Now          func() time.Time
	ProcessAlive func(pid int) bool
}

// Queue is a handle on the queue state in one directory.
type Queue struct {
	dir          string
	slots        int
	staleAfter   time.Duration
	poll         time.Duration
	now          func() time.Time
	processAlive func(pid int) bool
	remotes      func() []Remote
	workerOf     func(Slot) string
	source       string
}

// Ticket is a caller waiting for a slot.
type Ticket struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Repo     string `json:"repo"`
	PID      int    `json:"pid"`
	QueuedAt int64  `json:"queuedAt"` // unix nanoseconds; the serving order
	// Scheduled lets the queue send the run to any target (its repository
	// set commitQueue.targets). Without it the run takes one of this
	// machine's slots, which is also what a ticket written before targets
	// existed means.
	Scheduled bool `json:"scheduled,omitempty"`
	// CanSkipChecks is whether the run's runner takes SkipChecks: a runner
	// from before it, and `acquire`, do not.
	CanSkipChecks bool `json:"canSkipChecks,omitempty"`
	// HeldAt, when above zero, is when the run went back in line on hold
	// (unix milliseconds): it keeps its place but is passed over until
	// Resume, because nothing else could have used the slot it gave up.
	HeldAt int64 `json:"heldAt,omitempty"`
	// EnqueuedAt is when the ticket really joined, set once a reorder moves
	// QueuedAt away from it. Zero means QueuedAt is still the arrival.
	EnqueuedAt int64 `json:"enqueuedAt,omitempty"`
}

// Arrived is when the ticket joined the line, in unix nanoseconds, whatever
// a reorder did to its place.
func (t Ticket) Arrived() int64 {
	if t.EnqueuedAt != 0 {
		return t.EnqueuedAt
	}
	return t.QueuedAt
}

// Slot is a held place in the queue. A run whose checks went to a remote
// worker hands its numbered slot back (Handoff) and keeps a remote hold:
// Number 0 and Worker set. A remote hold counts as held for Holds, Stop and
// the dashboard, but not toward the machine's slot count.
type Slot struct {
	Number    int    `json:"slot"`
	Name      string `json:"name"`
	Repo      string `json:"repo"`
	PID       int    `json:"pid"`
	QueuedAt  int64  `json:"queuedAt"`  // unix nanoseconds, from the ticket
	StartedAt int64  `json:"startedAt"` // unix nanoseconds
	// Worker is the label of the remote worker a handed-off run's checks
	// run on; empty for one of this machine's numbered slots.
	Worker string `json:"worker,omitempty"`
	// LocalSlot is the numbered slot a remote hold handed back.
	LocalSlot int `json:"localSlot,omitempty"`
	// Target is where the queue sent the run's checks, when remote workers
	// are configured: TargetLocal for one of this machine's slots, or the
	// worker's name for a remote hold. Empty when the hook chooses.
	Target string `json:"target,omitempty"`
	// CanSkipChecks is whether the run's runner takes SkipChecks, from its
	// ticket.
	CanSkipChecks bool `json:"canSkipChecks,omitempty"`
}

// Remote reports whether s is a remote hold rather than one of this
// machine's numbered slots.
func (s Slot) Remote() bool { return s.Number == 0 }

// Caller identifies who is asking for a slot. Name and Repo together must
// be unique among live callers; Release frees by that pair.
type Caller struct {
	Name string
	Repo string
	// PID owns the slot once granted. A caller that holds the slot across
	// several processes (acquire now, release later) passes the long-lived
	// one, such as its shell. Zero means this process.
	PID int
	// WaiterPID owns the ticket while waiting: the process blocked in
	// Acquire, so a waiter that is killed leaves a ticket that is reaped
	// rather than one that blocks the line. Zero means this process.
	WaiterPID int
	// Scheduled lets the queue send the caller to a remote worker, for a
	// repository whose hook takes COMMIT_QUEUE_TARGET. Otherwise it takes
	// one of this machine's slots.
	Scheduled bool
	// CanSkipChecks lets SkipChecks take the caller out of the line, when
	// Acquire returns ErrChecksSkipped instead of a slot. A caller that has
	// its slot finds the request in its control file.
	CanSkipChecks bool
	// Hold queues the caller on hold (Ticket.HeldAt).
	Hold bool
	// OnResume, if set, is called once when that hold is lifted. It must not
	// call the queue.
	OnResume func()
	// OnPin, if set, is called when the pin of a waiting Scheduled caller
	// changes, at the latest before Acquire returns its slot, and when the pin
	// cannot be read.
	OnPin func(Pin)
}

func (c Caller) slotPID() int {
	if c.PID > 0 {
		return c.PID
	}
	return os.Getpid()
}

func (c Caller) waiterPID() int {
	if c.WaiterPID > 0 {
		return c.WaiterPID
	}
	return os.Getpid()
}

// New opens the queue in opts.Dir, creating its directories.
func New(opts Options) (*Queue, error) {
	if opts.Dir == "" {
		return nil, fmt.Errorf("commitqueue: no state directory")
	}
	q := &Queue{
		dir:          opts.Dir,
		slots:        opts.Slots,
		staleAfter:   opts.StaleAfter,
		poll:         opts.Poll,
		now:          opts.Now,
		processAlive: opts.ProcessAlive,
		remotes:      opts.Remotes,
		workerOf:     opts.WorkerOf,
		source:       opts.Source,
	}
	if q.slots <= 0 {
		q.slots = DefaultSlots
	}
	if q.staleAfter <= 0 {
		q.staleAfter = DefaultStaleAfter
	}
	if q.poll <= 0 {
		q.poll = DefaultPoll
	}
	if q.now == nil {
		q.now = time.Now
	}
	if q.processAlive == nil {
		q.processAlive = processAlive
	}
	for _, sub := range []string{q.ticketDir(), q.slotDir()} {
		if err := os.MkdirAll(sub, 0o755); err != nil {
			return nil, fmt.Errorf("commitqueue: create %s: %w", sub, err)
		}
	}
	return q, nil
}

// Dir is the state directory.
func (q *Queue) Dir() string { return q.dir }

// SlotCount is how many slots the queue hands out.
func (q *Queue) SlotCount() int { return q.slots }

func (q *Queue) ticketDir() string { return filepath.Join(q.dir, "tickets") }
func (q *Queue) slotDir() string   { return filepath.Join(q.dir, "slots") }
func (q *Queue) lockPath() string  { return filepath.Join(q.dir, "queue.lock") }

func (q *Queue) ticketPath(id string) string {
	return filepath.Join(q.ticketDir(), id+".json")
}

func (q *Queue) slotPath(n int) string {
	return filepath.Join(q.slotDir(), fmt.Sprintf("slot-%d.json", n))
}

func (q *Queue) remotePath(name, repo string) string {
	return filepath.Join(q.slotDir(), "remote-"+RepoKey(repo)+"-"+FileSafe(name)+".json")
}

// pathOf is the file that records s.
func (q *Queue) pathOf(s Slot) string {
	if s.Remote() {
		return q.remotePath(s.Name, s.Repo)
	}
	return q.slotPath(s.Number)
}
