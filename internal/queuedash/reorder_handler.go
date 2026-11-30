package queuedash

import (
	"encoding/json"
	"net/http"
	"time"
)

// maxReorderBody caps the request body: a few hundred ticket ids at most.
const maxReorderBody = 64 << 10

// reorderRequest is the waiting line as the page now wants it, next first.
type reorderRequest struct {
	IDs []string `json:"ids"`
}

// handleReorderWaiting answers POST /api/waiting/reorder with 204 once the
// line is in the requested order. Waiters the page did not list (they joined
// after it rendered) stay behind the listed ones; listed ids that have left
// are ignored. Same-origin JSON only, as for every action.
func (d *Dashboard) handleReorderWaiting(w http.ResponseWriter, r *http.Request) {
	if status, msg := checkActionRequest(r); status != 0 {
		http.Error(w, msg, status)
		return
	}
	var req reorderRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxReorderBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil || len(req.IDs) == 0 {
		http.Error(w, "body must be {\"ids\": [ticket ids, next first]}", http.StatusBadRequest)
		return
	}
	if err := d.reorderWaiting(req.IDs); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// reorderWaiting reorders the line, then drops the cached scan so the next
// poll shows the new order.
func (d *Dashboard) reorderWaiting(ids []string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.collector.queue.Reorder(ids); err != nil {
		return err
	}
	d.lastAt = time.Time{}
	return nil
}
