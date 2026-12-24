package queuedash

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"github.com/milehighideas/claude-hooks/internal/commitqueue"
)

// askRequest names a queued run and the e2e suites it should run, by their
// config's names, or with Undo the ones it need not run after all.
type askRequest struct {
	RepoKey string   `json:"repoKey"`
	Name    string   `json:"name"`
	Suites  []string `json:"suites"`
	Undo    bool     `json:"undo,omitempty"`
}

// handleAskE2E answers POST /api/runs/with-e2e with 204 once the run's control
// file names the suites. 409 is a run too far along to take them, or one whose
// e2e is to be skipped; 400 a suite its config does not have.
func (d *Dashboard) handleAskE2E(w http.ResponseWriter, r *http.Request) {
	if status, msg := checkActionRequest(r); status != 0 {
		http.Error(w, msg, status)
		return
	}
	var req askRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRemoveBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil || req.Name == "" || req.RepoKey == "" ||
		len(req.Suites) == 0 || slices.Contains(req.Suites, "") {
		http.Error(w, "body must be {\"repoKey\", \"name\", \"suites\"[, \"undo\"]}", http.StatusBadRequest)
		return
	}
	err := d.act(func() error {
		ref, err := d.queuedRef(stopRequest{RepoKey: req.RepoKey, Name: req.Name})
		if err != nil {
			return err
		}
		if req.Undo {
			return d.collector.queue.UnaskE2E(ref, req.Suites...)
		}
		return d.collector.AskE2E(ref, d.now(), req.Suites...)
	})
	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, ErrUnknownSuite):
		http.Error(w, err.Error(), http.StatusBadRequest)
	case errors.Is(err, ErrTooLateForE2E), errors.Is(err, commitqueue.ErrE2ESkipped):
		http.Error(w, err.Error(), http.StatusConflict)
	default:
		http.Error(w, err.Error(), stopErrorStatus(err))
	}
}
