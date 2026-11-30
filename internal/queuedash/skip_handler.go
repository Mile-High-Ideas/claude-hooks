package queuedash

import (
	"encoding/json"
	"net/http"
)

// skipRequest names a queued run and the step it should skip.
type skipRequest struct {
	RepoKey string `json:"repoKey"`
	Name    string `json:"name"`
	Step    string `json:"step"`
}

// handleSkipStep answers POST /api/runs/skip with 204 once the run's control
// file lists the step. Its pre-commit check skips the step if it has not
// started, and ends it if it is a running test or e2e suite.
func (d *Dashboard) handleSkipStep(w http.ResponseWriter, r *http.Request) {
	if status, msg := checkActionRequest(r); status != 0 {
		http.Error(w, msg, status)
		return
	}
	var req skipRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRemoveBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil || req.Name == "" || req.RepoKey == "" || req.Step == "" {
		http.Error(w, "body must be {\"repoKey\", \"name\", \"step\"}", http.StatusBadRequest)
		return
	}
	err := d.act(func() error {
		ref, err := d.queuedRef(stopRequest{RepoKey: req.RepoKey, Name: req.Name})
		if err != nil {
			return err
		}
		return d.collector.queue.Skip(ref, req.Step)
	})
	if err != nil {
		http.Error(w, err.Error(), stopErrorStatus(err))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
