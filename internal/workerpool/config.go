// Package workerpool picks a remote machine for a pre-commit run from a
// machine-wide list of workers shared by every repository on this machine.
//
// The list is ~/.config/claude-hooks/workers.json (WorkersFileEnv overrides
// it). Each worker is reached over ssh and keeps its slot locks under one
// root directory (<root>/slot-<n>.lock) whatever repository a run comes
// from, so repositories sharing a worker never run more than its slots at
// once. A repository keeps its checkout per slot at <root>/slot-<n>/<repo>.
//
// With no file, Load reports NotConfigured and each repository keeps its own
// single-runner setup.
package workerpool

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// WorkersFileEnv names a workers file to use instead of the default one.
const WorkersFileEnv = "CLAUDE_HOOKS_WORKERS"

// DefaultRoot is the directory, relative to the worker's home, that holds
// its slot locks and per-slot checkouts.
const DefaultRoot = "precommit"

// ErrNotConfigured: there is no workers file.
var ErrNotConfigured = errors.New("workerpool: no workers file")

// Worker is one remote machine that can run pre-commit checks.
type Worker struct {
	// Name identifies the worker, such as "tower-ci".
	Name string `json:"name"`
	// Host is the ssh destination, usually an ~/.ssh/config alias.
	Host string `json:"host"`
	// Label is the short name the commit-queue dashboard shows, such as
	// "Tower"; defaults to Name.
	Label string `json:"label"`
	// Slots is how many runs, from any repository, it takes at once.
	Slots int `json:"slots"`
	// OS is "linux" or "macos"; it is also a capability.
	OS string `json:"os"`
	// Capabilities say what runs it can take, such as "android-e2e",
	// "ios-e2e" or "light" (only light checks).
	Capabilities []string `json:"capabilities"`
	// Root is the slot directory relative to the worker's home; defaults
	// to DefaultRoot.
	Root string `json:"root"`
	// Enabled false takes the worker out of the pool without deleting it.
	Enabled *bool `json:"enabled"`
}

// IsEnabled reports whether the worker takes runs.
func (w Worker) IsEnabled() bool { return w.Enabled == nil || *w.Enabled }

// Has reports whether the worker has every capability in needs. Its OS
// counts as one.
func (w Worker) Has(needs []string) bool {
	for _, need := range needs {
		if need != w.OS && !slices.Contains(w.Capabilities, need) {
			return false
		}
	}
	return true
}

// DefaultLocalLabel names this machine among the targets a run can be sent
// to when the workers file does not.
const DefaultLocalLabel = "Local"

// file is the workers file as written.
type file struct {
	// LocalLabel is what the dashboard calls this machine as a target, such
	// as "M4".
	LocalLabel string   `json:"localLabel"`
	Workers    []Worker `json:"workers"`
	// CloudInbox is the ssh host that runs `commit-queue inbox serve`, whose
	// cloud runs the dashboard shows.
	CloudInbox string `json:"cloudInbox"`
}

// Pool is a loaded workers file.
type Pool struct {
	Workers    []Worker
	LocalLabel string
	CloudInbox string
}

// DefaultPath is the workers file this machine uses: WorkersFileEnv, else
// $XDG_CONFIG_HOME/claude-hooks/workers.json, else
// ~/.config/claude-hooks/workers.json.
func DefaultPath() string {
	if p := os.Getenv(WorkersFileEnv); p != "" {
		return p
	}
	if dir := os.Getenv("XDG_CONFIG_HOME"); dir != "" {
		return filepath.Join(dir, "claude-hooks", "workers.json")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(".config", "claude-hooks", "workers.json")
	}
	return filepath.Join(home, ".config", "claude-hooks", "workers.json")
}

// Load reads and checks the workers file at path, filling in defaults, and
// returns its workers. It returns ErrNotConfigured when the file does not
// exist.
func Load(path string) ([]Worker, error) {
	pool, err := LoadPool(path)
	return pool.Workers, err
}

// LoadPool is Load with the rest of the file.
func LoadPool(path string) (Pool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Pool{}, ErrNotConfigured
	}
	if err != nil {
		return Pool{}, fmt.Errorf("workerpool: read %s: %w", path, err)
	}
	var f file
	if err := json.Unmarshal(data, &f); err != nil {
		return Pool{}, fmt.Errorf("workerpool: parse %s: %w", path, err)
	}
	workers, err := normalize(f.Workers)
	if err != nil {
		return Pool{}, err
	}
	label := strings.TrimSpace(f.LocalLabel)
	if label == "" {
		label = DefaultLocalLabel
	}
	return Pool{Workers: workers, LocalLabel: label, CloudInbox: strings.TrimSpace(f.CloudInbox)}, nil
}

// normalize fills in defaults and refuses a list that cannot work.
func normalize(workers []Worker) ([]Worker, error) {
	seen := map[string]bool{}
	out := make([]Worker, 0, len(workers))
	for i, w := range workers {
		if w.Name == "" {
			return nil, fmt.Errorf("workerpool: worker %d has no name", i+1)
		}
		if seen[w.Name] {
			return nil, fmt.Errorf("workerpool: worker %q is listed twice", w.Name)
		}
		seen[w.Name] = true
		if w.Host == "" {
			return nil, fmt.Errorf("workerpool: worker %q has no host", w.Name)
		}
		if w.Slots < 1 {
			return nil, fmt.Errorf("workerpool: worker %q needs slots of 1 or more", w.Name)
		}
		switch w.OS {
		case "linux", "macos":
		default:
			return nil, fmt.Errorf("workerpool: worker %q: os must be linux or macos, got %q", w.Name, w.OS)
		}
		if w.Label == "" {
			w.Label = w.Name
		}
		if w.Root == "" {
			w.Root = DefaultRoot
		}
		if strings.HasPrefix(w.Root, "/") || strings.Contains(w.Root, "..") {
			return nil, fmt.Errorf("workerpool: worker %q: root must be relative to its home, got %q", w.Name, w.Root)
		}
		out = append(out, w)
	}
	return out, nil
}
