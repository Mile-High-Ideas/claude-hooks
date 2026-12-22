package queuedash

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/milehighideas/claude-hooks/internal/commitqueue"
)

// stopRequest names the run to stop: running, or waiting in line.
type stopRequest struct {
	RepoKey string `json:"repoKey"`
	Name    string `json:"name"`
}

// handleStopRun answers POST /api/runs/stop with 204 once the run's runner
// has been told to stop: a running commit is aborted and frees its slot, a
// waiting one leaves the line. Same-origin JSON only, as for every action.
func (d *Dashboard) handleStopRun(w http.ResponseWriter, r *http.Request) {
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
	if err := d.stopRun(req); err != nil {
		http.Error(w, err.Error(), stopErrorStatus(err))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// stopRun finds the run's repository in the queue, never from the request,
// then stops it and drops the cached scan.
func (d *Dashboard) stopRun(req stopRequest) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	repo, err := d.queuedRepo(req)
	if err != nil {
		return err
	}
	if _, err := d.collector.queue.Stop(req.Name, repo); err != nil {
		return err
	}
	d.lastAt = time.Time{}
	return nil
}

// queuedRef is the run req names, with its repository from the queue.
func (d *Dashboard) queuedRef(req stopRequest) (commitqueue.RunRef, error) {
	repo, err := d.queuedRepo(req)
	return commitqueue.RunRef{Name: req.Name, Repo: repo}, err
}

// queuedRepo is the repository of the slot or ticket named by req.
func (d *Dashboard) queuedRepo(req stopRequest) (string, error) {
	snap, err := d.collector.queue.Snapshot()
	if err != nil {
		return "", err
	}
	for _, s := range snap.Held {
		if s.Name == req.Name && commitqueue.RepoKey(s.Repo) == req.RepoKey {
			return s.Repo, nil
		}
	}
	for _, t := range snap.Waiting {
		if t.Name == req.Name && commitqueue.RepoKey(t.Repo) == req.RepoKey {
			return t.Repo, nil
		}
	}
	return "", commitqueue.ErrNotQueued
}

// stopErrorStatus maps a Stop error to an HTTP status.
func stopErrorStatus(err error) int {
	switch {
	case errors.Is(err, commitqueue.ErrNotQueued), errors.Is(err, commitqueue.ErrNotWaiting):
		return http.StatusNotFound
	case errors.Is(err, commitqueue.ErrNotRunning), errors.Is(err, commitqueue.ErrNotARunner),
		errors.Is(err, commitqueue.ErrChecksStarted), errors.Is(err, commitqueue.ErrCannotSkipChecks):
		return http.StatusConflict
	default:
		return http.StatusInternalServerError
	}
}
