package queuedash

import (
	"encoding/json"
	"net/http"
)

// pauseRequest names a running run to pause, or with Resume to resume.
type pauseRequest struct {
	RepoKey string `json:"repoKey"`
	Name    string `json:"name"`
	Resume  bool   `json:"resume,omitempty"`
}

// handlePauseRun answers POST /api/runs/pause with 204 once the run's
// control file says paused (or, with resume, no longer paused). Its
// pre-commit check freezes the running steps within a second or two and
// starts no new one; the run keeps its slot. A waiting run is refused (409).
func (d *Dashboard) handlePauseRun(w http.ResponseWriter, r *http.Request) {
	if status, msg := checkActionRequest(r); status != 0 {
		http.Error(w, msg, status)
		return
	}
	var req pauseRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRemoveBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil || req.Name == "" || req.RepoKey == "" {
		http.Error(w, "body must be {\"repoKey\", \"name\"[, \"resume\"]}", http.StatusBadRequest)
		return
	}
	err := d.act(func() error {
		ref, err := d.queuedRef(stopRequest{RepoKey: req.RepoKey, Name: req.Name})
		if err != nil {
			return err
		}
		if req.Resume {
			return d.collector.queue.Resume(ref)
		}
		return d.collector.queue.Pause(ref)
	})
	if err != nil {
		http.Error(w, err.Error(), stopErrorStatus(err))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
