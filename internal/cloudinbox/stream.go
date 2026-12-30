package cloudinbox

import (
	"context"
	"encoding/json"
	"io"
	"path/filepath"
	"time"
)

// pollEvery is how often Stream looks for new reports, and beatEvery how often
// it says that it is still there when it finds none.
const (
	pollEvery = time.Second
	beatEvery = 5 * time.Second
)

// message is one line of the stream.
type message struct {
	// Now is the inbox's clock (Unix ms).
	Now int64 `json:"now"`
	// Start is true on the first line; the runs that follow are all there are.
	Start bool   `json:"start,omitempty"`
	Entry *Entry `json:"entry,omitempty"`
}

// Stream writes every run in the store to out, one JSON object per line, and
// then each one again as its reports come, until ctx ends or out is closed.
func (s *Store) Stream(ctx context.Context, out io.Writer) error {
	enc := json.NewEncoder(out)
	if err := enc.Encode(message{Now: time.Now().UnixMilli(), Start: true}); err != nil {
		return err
	}
	seen := map[string]time.Time{}
	lastLine := time.Now()
	for {
		files, err := s.files()
		if err != nil {
			return err
		}
		current := make(map[string]time.Time, len(files))
		for _, f := range files {
			at := f.ModTime()
			current[f.Name()] = at
			if last, ok := seen[f.Name()]; ok && last.Equal(at) {
				continue
			}
			entry, err := readEntry(filepath.Join(s.dir, f.Name()))
			if err != nil {
				continue // pruned meanwhile, or not ours
			}
			if err := enc.Encode(message{Now: time.Now().UnixMilli(), Entry: &entry}); err != nil {
				return err
			}
			lastLine = time.Now()
		}
		seen = current
		if time.Since(lastLine) >= beatEvery {
			if err := enc.Encode(message{Now: time.Now().UnixMilli()}); err != nil {
				return err
			}
			lastLine = time.Now()
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(pollEvery):
		}
	}
}
