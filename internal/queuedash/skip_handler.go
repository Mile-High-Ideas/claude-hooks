package queuedash

import (
	"encoding/json"
	"net/http"
	"slices"
)

// skipRequest names a queued run and the step or steps it should skip, or with
// Undo the ones to take back off its skip list.
type skipRequest struct {
	RepoKey string `json:"repoKey"`
	Name    string `json:"name"`
	Step    string `json:"step,omitempty"`
	// Steps are several at once, such as every suite of a group.
	Steps []string `json:"steps,omitempty"`
	Undo  bool     `json:"undo,omitempty"`
}

// steps is what the request is about, or nil when it does not say.
func (r skipRequest) steps() []string {
	if r.Step != "" {
		return append([]string{r.Step}, r.Steps...)
	}
	if slices.Contains(r.Steps, "") {
		return nil
	}
	return r.Steps
}

// handleSkipStep answers POST /api/runs/skip with 204 once the run's control
// file lists the step. Its pre-commit check skips the step if it has not
// started, and ends it if it is running and only reads. With undo it
// answers 204 once the step is off the list again, for a run that has not
// reached it: a step already skipped stays skipped.
func (d *Dashboard) handleSkipStep(w http.ResponseWriter, r *http.Request) {
	if status, msg := checkActionRequest(r); status != 0 {
		http.Error(w, msg, status)
		return
	}
	var req skipRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRemoveBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil || req.Name == "" || req.RepoKey == "" || len(req.steps()) == 0 {
		http.Error(w, "body must be {\"repoKey\", \"name\", \"step\" or \"steps\"[, \"undo\"]}", http.StatusBadRequest)
		return
	}
	err := d.act(func() error {
		ref, err := d.queuedRef(stopRequest{RepoKey: req.RepoKey, Name: req.Name})
		if err != nil {
			return err
		}
		if req.Undo {
			return d.collector.queue.Unskip(ref, req.steps()...)
		}
		return d.collector.queue.Skip(ref, req.steps()...)
	})
	if err != nil {
		http.Error(w, err.Error(), stopErrorStatus(err))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
