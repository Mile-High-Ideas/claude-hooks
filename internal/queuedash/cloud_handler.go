package queuedash

import "net/http"

// handleCloudLog serves the end of a cloud run's log: GET
// /api/cloud/log?id=<cloud run id>.
func (d *Dashboard) handleCloudLog(w http.ResponseWriter, r *http.Request) {
	if d.cloud == nil {
		http.NotFound(w, r)
		return
	}
	log, ok := d.cloud.Log(r.URL.Query().Get("id"))
	if !ok {
		http.Error(w, "no such cloud run", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(log))
}
