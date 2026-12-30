// Package cloudinbox carries the runs of cloud sessions to a dashboard on
// another machine. Neither can reach the other: a cloud session has no address
// and the dashboard's machine sleeps. So a machine that is always on holds an
// inbox between them:
//
//	cloud session  --https-->  inbox (Server, Store)  --ssh-->  dashboard (Follower)
//
// A session can only add its reports. Reading them takes an ssh login on the
// inbox's machine.
package cloudinbox

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/milehighideas/claude-hooks/internal/queuedash"
)

const (
	// keepFor is how long the inbox keeps a run after its last report.
	keepFor = 48 * time.Hour
	// keepRuns is how many runs it keeps at most, the newest.
	keepRuns = 100
	fileExt  = ".json"
)

// Entry is one run in the inbox.
type Entry struct {
	ID string `json:"id"`
	// ReceivedAt is when its last report came (Unix ms, the inbox's clock).
	ReceivedAt int64                 `json:"receivedAt"`
	Report     queuedash.CloudReport `json:"report"`
}

// Store keeps each run's last report as one file in a folder.
type Store struct {
	dir string
	mu  sync.Mutex
}

// OpenStore makes the folder dir, readable by this user only: logs can quote
// private code.
func OpenStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create inbox: %w", err)
	}
	return &Store{dir: dir}, nil
}

var sessionID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,100}$`)

// entryID names a run for its whole life, or says what the report lacks.
func entryID(r queuedash.CloudReport) (string, error) {
	switch {
	case !sessionID.MatchString(r.Session):
		return "", errors.New("the report names no session")
	case r.Run.Name == "" || r.Run.RepoKey == "" || r.Run.QueuedAt == nil:
		return "", errors.New("the report names no run")
	}
	switch r.Run.State {
	case queuedash.StateWaiting, queuedash.StateRunning, queuedash.StateFinished, queuedash.StateAbandoned:
	default:
		return "", fmt.Errorf("unknown run state %q", r.Run.State)
	}
	return fmt.Sprintf("%s/%s/%s@%d", r.Session, r.Run.RepoKey, r.Run.Name, *r.Run.QueuedAt), nil
}

func (s *Store) path(id string) string {
	sum := sha256.Sum256([]byte(id))
	return filepath.Join(s.dir, hex.EncodeToString(sum[:16])+fileExt)
}

// ErrBadReport wraps what is wrong with a report that Put refuses.
var ErrBadReport = errors.New("bad report")

// Put stores r as its run's last report. One that was overtaken on its way by a
// newer one is dropped.
func (s *Store) Put(r queuedash.CloudReport, now time.Time) error {
	id, err := entryID(r)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrBadReport, err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	path := s.path(id)
	if last, err := readEntry(path); err == nil && last.Report.SentAt > r.SentAt {
		return nil
	}
	data, err := json.Marshal(Entry{ID: id, ReceivedAt: now.UnixMilli(), Report: r})
	if err != nil {
		return fmt.Errorf("encode report: %w", err)
	}
	if err := writeFile(path, data); err != nil {
		return err
	}
	return s.prune(now)
}

// writeFile replaces path in one step, so a follower never reads half a file.
func writeFile(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".new-*")
	if err != nil {
		return fmt.Errorf("store report: %w", err)
	}
	_, err = tmp.Write(data)
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
		return fmt.Errorf("store report: %w", err)
	}
	return nil
}

func readEntry(path string) (Entry, error) {
	var e Entry
	data, err := os.ReadFile(path)
	if err != nil {
		return e, err
	}
	return e, json.Unmarshal(data, &e)
}

// files lists the stored runs, the last reported first.
func (s *Store) files() ([]fs.FileInfo, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, fmt.Errorf("read inbox: %w", err)
	}
	var out []fs.FileInfo
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") || !strings.HasSuffix(e.Name(), fileExt) {
			continue
		}
		if info, err := e.Info(); err == nil {
			out = append(out, info)
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].ModTime().After(out[b].ModTime()) })
	return out, nil
}

func (s *Store) prune(now time.Time) error {
	files, err := s.files()
	if err != nil {
		return err
	}
	for i, f := range files {
		if i >= keepRuns || now.Sub(f.ModTime()) > keepFor {
			_ = os.Remove(filepath.Join(s.dir, f.Name()))
		}
	}
	return nil
}
