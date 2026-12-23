package workerpool

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// ReachabilityFile is the file, in the commit queue's state directory, where
// the dashboard records which workers answered its last probe. The queue
// reads it to keep runs off a worker that is down.
const ReachabilityFile = "workers-status.json"

// ReachabilityTTL is how long a recorded probe counts. Past it, or with no
// record at all, a worker is taken to be reachable.
const ReachabilityTTL = 3 * time.Minute

// missesUntilDown is how many probes in a row a worker that was answering must
// miss before it counts as down. One slow answer, from a busy machine or a poor
// link, says little, and the queue sends no runs to a worker that is down.
const missesUntilDown = 2

// reachability is one worker's last probe as recorded.
type reachability struct {
	Reachable bool   `json:"reachable"`
	Held      int    `json:"held"`
	Error     string `json:"error,omitempty"`
	CheckedAt int64  `json:"checkedAt"` // unix seconds
	// Misses counts the probes in a row it has not answered.
	Misses int `json:"misses,omitempty"`
}

// after is the record of status st, given the worker's record before it: a
// miss right after an answer keeps the answer, with its held slots.
func (before reachability) after(st Status, now time.Time) reachability {
	if st.Reachable {
		return reachability{Reachable: true, Held: st.Held, CheckedAt: now.Unix()}
	}
	record := reachability{Error: st.Error, CheckedAt: now.Unix(), Misses: before.Misses + 1}
	if before.Reachable && record.Misses < missesUntilDown {
		record.Reachable, record.Held = true, before.Held
	}
	return record
}

// readReachability reads the records at path; none when it is missing or
// unreadable.
func readReachability(path string) map[string]reachability {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var recorded map[string]reachability
	if json.Unmarshal(data, &recorded) != nil {
		return nil
	}
	return recorded
}

// WriteReachability records statuses, probed at now, to path atomically. A
// worker recorded there as answering within ReachabilityTTL stays so until it
// has missed missesUntilDown probes in a row.
func WriteReachability(path string, statuses []Status, now time.Time) error {
	recorded := readReachability(path)
	out := map[string]reachability{}
	for _, st := range statuses {
		before := recorded[st.Worker.Name]
		if now.Sub(time.Unix(before.CheckedAt, 0)) > ReachabilityTTL {
			before = reachability{}
		}
		out[st.Worker.Name] = before.after(st, now)
	}
	return writeReachability(path, out)
}

// writeReachability writes records to path atomically. Runners and the
// dashboard may write at once, so each has a temporary file of its own.
func writeReachability(path string, records map[string]reachability) error {
	data, err := json.Marshal(records)
	if err != nil {
		return fmt.Errorf("workerpool: encode reachability: %w", err)
	}
	tmp := filepath.Join(filepath.Dir(path), fmt.Sprintf(".%s.%d.tmp", filepath.Base(path), os.Getpid()))
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("workerpool: write reachability: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("workerpool: write reachability: %w", err)
	}
	return nil
}

// RecordProbe records st, one worker's probe at now, to path, and keeps the
// others' records. Unlike WriteReachability it takes a miss at its word, so give
// it a status found with patience.
func RecordProbe(path string, st Status, now time.Time) error {
	recorded := readReachability(path)
	if recorded == nil {
		recorded = map[string]reachability{}
	}
	recorded[st.Worker.Name] = reachability{}.after(st, now)
	return writeReachability(path, recorded)
}

// Unreachable returns the workers recorded at path as not answering within
// ReachabilityTTL of now. A missing or unreadable file records none.
func Unreachable(path string, now time.Time) map[string]bool {
	down := map[string]bool{}
	for name, r := range readReachability(path) {
		if !r.Reachable && now.Sub(time.Unix(r.CheckedAt, 0)) <= ReachabilityTTL {
			down[name] = true
		}
	}
	return down
}

// Recorded is one worker's last probe as the dashboard recorded it.
type Recorded struct {
	Reachable bool
	// Held is how many of its slot locks live runs held, from any repo.
	Held int
}

// RecordedStatuses returns the workers' probes recorded at path within
// ReachabilityTTL of now, by worker name. A worker with no record, or only
// an older one, is left out; so is everything when the file is missing.
func RecordedStatuses(path string, now time.Time) map[string]Recorded {
	out := map[string]Recorded{}
	for name, r := range readReachability(path) {
		if now.Sub(time.Unix(r.CheckedAt, 0)) <= ReachabilityTTL {
			out[name] = Recorded{Reachable: r.Reachable, Held: r.Held}
		}
	}
	return out
}
