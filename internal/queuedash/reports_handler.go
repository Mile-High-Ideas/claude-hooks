package queuedash

import (
	"encoding/json"
	"errors"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
)

// ReportsPrefix serves report files: /reports/<escaped run id>/<path>. The
// id is one path segment (its slashes escaped), so a Playwright HTML report
// opened from here still finds the files it links relatively.
const ReportsPrefix = "/reports/"

// findRun looks a run up by id in the last scan, then in the history.
func (d *Dashboard) findRun(id string) (Run, bool) {
	d.mu.Lock()
	for _, r := range d.lastScan.Runs {
		if r.ID == id {
			d.mu.Unlock()
			return r, true
		}
	}
	d.mu.Unlock()
	return d.history.Get(id)
}

// reportDirFor is the report folder of the run with id, that of all its parts.
func (d *Dashboard) reportDirFor(id string) (string, error) {
	run, ok := d.findRun(id)
	if !ok {
		return "", errUnknownRun
	}
	if run.ReportDir == nil || *run.ReportDir == "" {
		return "", errNoReport
	}
	return wholeReportDir(*run.ReportDir), nil
}

var errUnknownRun = errors.New("no such run")

// handleListReports answers GET /api/runs/reports?id=<run id> with the
// run's report folder, grouped by check.
func (d *Dashboard) handleListReports(w http.ResponseWriter, r *http.Request) {
	if !allowLocalRead(w, r) {
		return
	}
	id := r.URL.Query().Get("id")
	dir, err := d.reportDirFor(id)
	if errors.Is(err, errUnknownRun) {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	listing := ReportListing{RunID: id, Groups: []ReportGroup{}}
	if err == nil {
		listing, err = ListReports(id, dir)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(listing)
}

// handleReportFile serves one file of a run's report folder. Text is sent
// as plain text whatever its extension, and every response is sandboxed so
// an HTML report runs in its own origin, never the dashboard's.
func (d *Dashboard) handleReportFile(w http.ResponseWriter, r *http.Request) {
	if !allowLocalRead(w, r) {
		return
	}
	id, rel, ok := splitReportURL(r.URL)
	if !ok {
		http.NotFound(w, r)
		return
	}
	dir, err := d.reportDirFor(id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	full, err := resolveReportFile(dir, rel)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	f, err := os.Open(full)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", reportContentType(rel))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox allow-scripts allow-popups allow-downloads")
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, path.Base(rel), info.ModTime(), f)
}

// splitReportURL reads /reports/<escaped id>/<path> from the escaped path,
// since the id's own slashes arrive escaped.
func splitReportURL(u *url.URL) (string, string, bool) {
	rest, ok := strings.CutPrefix(u.EscapedPath(), ReportsPrefix)
	if !ok {
		return "", "", false
	}
	rawID, rawRel, ok := strings.Cut(rest, "/")
	if !ok || rawID == "" || rawRel == "" {
		return "", "", false
	}
	id, err := url.PathUnescape(rawID)
	if err != nil {
		return "", "", false
	}
	rel, err := url.PathUnescape(rawRel)
	if err != nil {
		return "", "", false
	}
	return id, rel, true
}

// reportContentType sends every text kind as plain text, so a .json or .md
// report reads in the browser rather than downloading.
func reportContentType(rel string) string {
	if reportKind(rel) == ReportText {
		return "text/plain; charset=utf-8"
	}
	if t := mime.TypeByExtension(path.Ext(rel)); t != "" {
		return t
	}
	return "application/octet-stream"
}

// allowLocalRead refuses a read whose Host is a name other than localhost.
// The dashboard listens on loopback; a page on another site that rebinds
// its own name to 127.0.0.1 would otherwise read report files through it.
func allowLocalRead(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return false
	}
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if host == "localhost" || net.ParseIP(host) != nil {
		return true
	}
	http.Error(w, "reports are served to localhost only", http.StatusForbidden)
	return false
}
