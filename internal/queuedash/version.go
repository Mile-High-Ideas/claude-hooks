package queuedash

import "net/http"

// VersionView is the version the dashboard server runs, and the installed
// one when that differs, which means a restart would switch to it.
type VersionView struct {
	Running   string `json:"running"`
	Installed string `json:"installed,omitempty"`
}

// SetVersion gives the dashboard the version it runs as, the changelog
// served at /api/changelog, and a reader for the version installed on disk,
// asked on every poll.
func (d *Dashboard) SetVersion(running, changelog string, installed func() string) {
	d.version = running
	d.changelog = changelog
	d.installed = installed
}

func (d *Dashboard) currentVersion() VersionView {
	view := VersionView{Running: d.version}
	if d.installed == nil {
		return view
	}
	if installed := d.installed(); installed != d.version {
		view.Installed = installed
	}
	return view
}

func (d *Dashboard) handleChangelog(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(d.changelog))
}
