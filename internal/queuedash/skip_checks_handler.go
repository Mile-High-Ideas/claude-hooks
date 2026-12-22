package queuedash

import (
	"encoding/json"
	"net/http"
)

// handleSkipChecks answers POST /api/runs/skip-checks with 204 once a waiting
// run is told to commit at once without any of its checks, and 409 for a run
// whose checks have started. Same-origin JSON only, as for every action.
func (d *Dashboard) handleSkipChecks(w http.ResponseWriter, r *http.Request) {
	if status, msg := checkActionRequest(r); status != 0 {
		http.Error(w, msg, status)
		return
	}
	var req stopRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRemoveBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil || req.Name == "" || req.RepoKey == "" {
		http.Error(w, "body must be {\"repoKey\", \"name\"}", http.StatusBadRequest)
		return
	}
	err := d.act(func() error {
		ref, err := d.queuedRef(req)
		if err != nil {
			return err
		}
		return d.collector.queue.SkipChecks(ref)
	})
	if err != nil {
		http.Error(w, err.Error(), stopErrorStatus(err))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
