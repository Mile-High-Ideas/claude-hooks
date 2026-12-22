package main

import (
	"os"
	"sync"
	"time"

	"github.com/milehighideas/claude-hooks/internal/buildinfo"
)

// installedVersion says which version of a binary is on disk, so a running
// dashboard can tell that another build replaced the one it started from.
// It reads the file, only when it has changed, and never runs it.
type installedVersion struct {
	path string
	read func(path string) (string, error)

	mu      sync.Mutex
	size    int64
	modTime time.Time
	version string
}

// watchInstalledVersion watches the binary at path, which is running now as
// version. Call it at startup, before the file can be replaced.
func watchInstalledVersion(path, version string) *installedVersion {
	w := &installedVersion{path: path, read: buildinfo.FileVersion, version: version}
	if info, err := os.Stat(path); err == nil {
		w.size, w.modTime = info.Size(), info.ModTime()
	}
	return w
}

// current returns the version on disk. While the file is missing or cannot be
// read (mid-copy) it returns the last version known.
func (w *installedVersion) current() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	info, err := os.Stat(w.path)
	if err != nil || (info.Size() == w.size && info.ModTime().Equal(w.modTime)) {
		return w.version
	}
	w.size, w.modTime = info.Size(), info.ModTime()
	if v, err := w.read(w.path); err == nil {
		w.version = v
	}
	return w.version
}

// installedVersionReader reads the version of the binary this process was
// started from, which an install can replace while the dashboard runs.
func installedVersionReader(running string) func() string {
	path, err := os.Executable()
	if err != nil {
		return func() string { return running }
	}
	return watchInstalledVersion(path, running).current
}
