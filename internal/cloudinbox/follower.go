package cloudinbox

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/milehighideas/claude-hooks/internal/queuedash"
)

const (
	// lostAfter is how long an unfinished run may go without a report. Its
	// runner sends one every few seconds, each with sendTimeout to arrive.
	lostAfter = 45 * time.Second
	// showFor is how long the dashboard shows a run after its last report.
	showFor = 24 * time.Hour
	// retryEvery is the pause before reading a lost inbox again.
	retryEvery = 10 * time.Second
)

// Open runs the inbox's stream on host and passes its output to read, until
// either ends.
type Open func(ctx context.Context, host string, read func(io.Reader) error) error

// Follower keeps a copy of the inbox for a dashboard. It implements
// queuedash.CloudSource.
type Follower struct {
	host func() string
	open Open

	mu      sync.Mutex
	reading string // the host, or "" without an inbox
	problem string
	entries map[string]Entry
	// inboxNow is the inbox's clock at its last line, and heardAt this
	// machine's.
	inboxNow int64
	heardAt  int64
}

// NewFollower follows the inbox on the host that host names, asked again
// before each connection; "" is no inbox.
func NewFollower(host func() string, open Open) *Follower {
	return &Follower{host: host, open: open, reading: host(), entries: map[string]Entry{}}
}

// Run follows the inbox until ctx ends, connecting again when it is lost.
func (f *Follower) Run(ctx context.Context) {
	for ctx.Err() == nil {
		host := f.host()
		f.mu.Lock()
		if host != f.reading {
			f.reading, f.problem = host, ""
			clear(f.entries)
		}
		f.mu.Unlock()
		if host != "" {
			err := f.open(ctx, host, f.read)
			if err == nil {
				err = errors.New("the connection ended")
			}
			f.mu.Lock()
			f.problem = fmt.Sprintf("Cannot read the cloud runs on %s: %v", host, err)
			f.mu.Unlock()
		}
		select {
		case <-ctx.Done():
		case <-time.After(retryEvery):
		}
	}
}

func (f *Follower) read(r io.Reader) error {
	dec := json.NewDecoder(r)
	for {
		var m message
		if err := dec.Decode(&m); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return fmt.Errorf("unexpected answer: %w", err)
		}
		f.apply(m, time.Now())
	}
}

func (f *Follower) apply(m message, now time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.problem = ""
	f.inboxNow, f.heardAt = m.Now, now.UnixMilli()
	if m.Start {
		clear(f.entries)
	}
	if m.Entry != nil {
		f.entries[m.Entry.ID] = *m.Entry
	}
	for id, e := range f.entries {
		if m.Now-e.ReceivedAt > showFor.Milliseconds() {
			delete(f.entries, id)
		}
	}
}

// View is the runs to show, those under way first and then the newest.
func (f *Follower) View(now time.Time) *queuedash.CloudView {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.reading == "" {
		return nil
	}
	view := &queuedash.CloudView{Runs: make([]queuedash.CloudRun, 0, len(f.entries)), Problem: f.problem}
	for _, e := range f.entries {
		view.Runs = append(view.Runs, f.runOf(e, now.UnixMilli()))
	}
	slices.SortFunc(view.Runs, func(a, b queuedash.CloudRun) int {
		return cmp.Or(
			cmp.Compare(rank(a), rank(b)),
			cmp.Compare(*b.Run.QueuedAt, *a.Run.QueuedAt),
			cmp.Compare(a.ID, b.ID),
		)
	})
	return view
}

func rank(r queuedash.CloudRun) int {
	switch {
	case r.Run.State == queuedash.StateFinished:
		return 2
	case r.Lost:
		return 1
	default:
		return 0
	}
}

// runOf measures a run to now while it reports, else to its last report.
func (f *Follower) runOf(e Entry, nowMs int64) queuedash.CloudRun {
	lost := e.Report.Run.State != queuedash.StateFinished &&
		f.inboxNow-e.ReceivedAt > lostAfter.Milliseconds()
	asOf := nowMs
	if lost || f.problem != "" {
		asOf = e.ReceivedAt + f.heardAt - f.inboxNow
	}
	return queuedash.CloudRun{
		ID:         e.ID,
		SessionURL: queuedash.SessionURL(e.Report.Session),
		Lost:       lost,
		AsOf:       asOf,
		Run:        e.Report.Run.AsOf(asOf),
	}
}

// Log is the end of a run's log, as its last report had it.
func (f *Follower) Log(id string) (string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	e, ok := f.entries[id]
	return e.Report.Log, ok
}

// followScript finds commit-queue where `just install` and the release put it:
// a command run over ssh gets no login PATH.
const followScript = `PATH="$HOME/.local/bin:$PATH" exec commit-queue inbox follow`

// SSH is Open over ssh. The keepalive ends a connection whose machine slept.
func SSH(ctx context.Context, host string, read func(io.Reader) error) error {
	cmd := exec.CommandContext(ctx, "ssh",
		"-o", "BatchMode=yes", "-o", "ConnectTimeout=10",
		"-o", "ServerAliveInterval=5", "-o", "ServerAliveCountMax=3",
		"--", host, followScript)
	cmd.WaitDelay = time.Second
	var said bytes.Buffer
	cmd.Stderr = &said
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	readErr := read(out)
	if readErr != nil {
		_ = cmd.Process.Kill()
	}
	err = cmd.Wait()
	if readErr != nil {
		return readErr
	}
	if err != nil {
		if text := strings.TrimSpace(said.String()); text != "" {
			lines := strings.Split(text, "\n")
			return errors.New(lines[len(lines)-1])
		}
	}
	return err
}
