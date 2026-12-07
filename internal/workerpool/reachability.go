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

// reachability is one worker's last probe as recorded.
type reachability struct {
	Reachable bool   `json:"reachable"`
	Held      int    `json:"held"`
	Error     string `json:"error,omitempty"`
	CheckedAt int64  `json:"checkedAt"` // unix seconds
}

// WriteReachability records statuses, probed at now, to path atomically.
func WriteReachability(path string, statuses []Status, now time.Time) error {
	out := map[string]reachability{}
	for _, st := range statuses {
		out[st.Worker.Name] = reachability{Reachable: st.Reachable, Held: st.Held, Error: st.Error, CheckedAt: now.Unix()}
	}
	data, err := json.Marshal(out)
	if err != nil {
		return fmt.Errorf("workerpool: encode reachability: %w", err)
	}
	tmp := filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+".tmp")
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("workerpool: write reachability: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("workerpool: write reachability: %w", err)
	}
	return nil
}

// Unreachable returns the workers recorded at path as not answering within
// ReachabilityTTL of now. A missing or unreadable file records none.
func Unreachable(path string, now time.Time) map[string]bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var recorded map[string]reachability
	if json.Unmarshal(data, &recorded) != nil {
		return nil
	}
	down := map[string]bool{}
	for name, r := range recorded {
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
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var recorded map[string]reachability
	if json.Unmarshal(data, &recorded) != nil {
		return nil
	}
	out := map[string]Recorded{}
	for name, r := range recorded {
		if now.Sub(time.Unix(r.CheckedAt, 0)) <= ReachabilityTTL {
			out[name] = Recorded{Reachable: r.Reachable, Held: r.Held}
		}
	}
	return out
}
