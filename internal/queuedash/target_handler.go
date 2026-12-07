package queuedash

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"github.com/milehighideas/claude-hooks/internal/commitqueue"
	"github.com/milehighideas/claude-hooks/internal/workerpool"
)

// SetTargets gives the dashboard the targets a waiting run can be sent to,
// read on every poll so an edited workers file shows at once. Without it the
// page shows no target picker.
func (d *Dashboard) SetTargets(targets func() []workerpool.Target) {
	d.targets = targets
}

func (d *Dashboard) currentTargets() []workerpool.Target {
	if d.targets == nil {
		return []workerpool.Target{}
	}
	if ts := d.targets(); ts != nil {
		return ts
	}
	return []workerpool.Target{}
}

// targetRequest names a waiting run and the target to send it to: a
// Target's value ("" for automatic).
type targetRequest struct {
	RepoKey string `json:"repoKey"`
	Name    string `json:"name"`
	Target  string `json:"target"`
}

// handleSetTarget answers POST /api/runs/target with 204 once the waiting
// run's control names the target, 400 for a target not on the list, and
// 409 for a run that has already started.
func (d *Dashboard) handleSetTarget(w http.ResponseWriter, r *http.Request) {
	if status, msg := checkActionRequest(r); status != 0 {
		http.Error(w, msg, status)
		return
	}
	var req targetRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRemoveBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil || req.Name == "" || req.RepoKey == "" {
		http.Error(w, "body must be {\"repoKey\", \"name\", \"target\"}", http.StatusBadRequest)
		return
	}
	known := slices.ContainsFunc(d.currentTargets(), func(t workerpool.Target) bool { return t.Value == req.Target })
	if !known {
		http.Error(w, "unknown target "+req.Target, http.StatusBadRequest)
		return
	}
	err := d.act(func() error {
		ref, err := d.queuedRef(stopRequest{RepoKey: req.RepoKey, Name: req.Name})
		if err != nil {
			return err
		}
		return d.collector.queue.SetTarget(ref, req.Target)
	})
	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, commitqueue.ErrAlreadyStarted):
		http.Error(w, err.Error(), http.StatusConflict)
	default:
		http.Error(w, err.Error(), stopErrorStatus(err))
	}
}
