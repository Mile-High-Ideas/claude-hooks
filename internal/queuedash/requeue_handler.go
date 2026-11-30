package queuedash

import (
	"encoding/json"
	"net/http"
	"time"
)

// requeueRequest names a running run to send back to the line. Position
// defaults to 2, behind whoever is next.
type requeueRequest struct {
	RepoKey  string `json:"repoKey"`
	Name     string `json:"name"`
	Position int    `json:"position"`
}

// swapRequest names a running run and the waiting run to take its slot.
type swapRequest struct {
	Running stopRequest `json:"running"`
	Waiting stopRequest `json:"waiting"`
}

// handleRequeueRun answers POST /api/runs/requeue with 204 once the running
// run is told to go back in line: its commit is aborted, its slot freed, and
// it reruns when served again.
func (d *Dashboard) handleRequeueRun(w http.ResponseWriter, r *http.Request) {
	if status, msg := checkActionRequest(r); status != 0 {
		http.Error(w, msg, status)
		return
	}
	var req requeueRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRemoveBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil || req.Name == "" || req.RepoKey == "" || req.Position < 0 {
		http.Error(w, "body must be {\"repoKey\", \"name\", \"position\"?}", http.StatusBadRequest)
		return
	}
	if req.Position == 0 {
		req.Position = 2
	}
	err := d.act(func() error {
		ref, err := d.queuedRef(stopRequest{RepoKey: req.RepoKey, Name: req.Name})
		if err != nil {
			return err
		}
		_, err = d.collector.queue.Requeue(ref, req.Position)
		return err
	})
	if err != nil {
		http.Error(w, err.Error(), stopErrorStatus(err))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleSwapRuns answers POST /api/runs/swap with 204 once the waiting run
// is at the front and the running one is on its way back in behind it.
func (d *Dashboard) handleSwapRuns(w http.ResponseWriter, r *http.Request) {
	if status, msg := checkActionRequest(r); status != 0 {
		http.Error(w, msg, status)
		return
	}
	var req swapRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRemoveBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil || req.Running.Name == "" || req.Waiting.Name == "" {
		http.Error(w, "body must be {\"running\": {\"repoKey\", \"name\"}, \"waiting\": {\"repoKey\", \"name\"}}", http.StatusBadRequest)
		return
	}
	err := d.act(func() error {
		running, err := d.queuedRef(req.Running)
		if err != nil {
			return err
		}
		waiting, err := d.queuedRef(req.Waiting)
		if err != nil {
			return err
		}
		return d.collector.queue.Swap(running, waiting)
	})
	if err != nil {
		http.Error(w, err.Error(), stopErrorStatus(err))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// act runs a queue action under the dashboard lock, then drops the cached
// scan so the next poll shows its effect.
func (d *Dashboard) act(action func() error) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := action(); err != nil {
		return err
	}
	d.lastAt = time.Time{}
	return nil
}
