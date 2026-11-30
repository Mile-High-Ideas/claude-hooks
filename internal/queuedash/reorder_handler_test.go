package queuedash

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/milehighideas/claude-hooks/internal/commitqueue"
)

// wait writes a waiting ticket for each name, in order, for testRepo.
func (f *queueFixture) wait(names ...string) {
	f.t.Helper()
	dir := filepath.Join(f.queue.Dir(), "tickets")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		f.t.Fatal(err)
	}
	for i, name := range names {
		ticket := commitqueue.Ticket{
			ID:       fmt.Sprintf("%020d-%d", 1_000+i, 500+i),
			Name:     name,
			Repo:     testRepo,
			PID:      500 + i,
			QueuedAt: int64(1_000 + i),
		}
		data, err := json.Marshal(ticket)
		if err != nil {
			f.t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, ticket.ID+".json"), data, 0o644); err != nil {
			f.t.Fatal(err)
		}
	}
}

func newReorderServer(t *testing.T) (*httptest.Server, DashboardState) {
	t.Helper()
	f := newQueueFixture(t)
	f.wait("first", "second", "third")
	history, err := OpenHistory(filepath.Join(t.TempDir(), "history.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(NewDashboard(NewCollector(f.queue, history, f.alive), history, 2, 20).Handler())
	t.Cleanup(srv.Close)
	return srv, dashState(t, srv.URL)
}

func waitingOrder(state DashboardState) string {
	names := make([]string, 0, len(state.Waiting))
	for _, w := range state.Waiting {
		names = append(names, w.Name)
	}
	return strings.Join(names, ",")
}

func postReorder(t *testing.T, base, origin, body string) int {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, base+"/api/waiting/reorder", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

func TestDashboardReordersTheLine(t *testing.T) {
	srv, before := newReorderServer(t)
	if got := waitingOrder(before); got != "first,second,third" {
		t.Fatalf("line before %s", got)
	}
	ids := map[string]string{}
	for _, w := range before.Waiting {
		ids[w.Name] = w.ID
	}

	body := fmt.Sprintf(`{"ids":[%q,%q]}`, ids["third"], ids["first"])
	if status := postReorder(t, srv.URL, srv.URL, body); status != http.StatusNoContent {
		t.Fatalf("POST reorder = %d, want 204", status)
	}

	if got := waitingOrder(dashState(t, srv.URL)); got != "third,first,second" {
		t.Errorf("line after %s, want third,first,second", got)
	}
}

func TestDashboardReorderRefusals(t *testing.T) {
	tests := []struct {
		name   string
		origin string
		body   string
		want   int
	}{
		{"cross-origin", "https://evil.example", `{"ids":["x"]}`, http.StatusForbidden},
		{"no ids", "", `{"ids":[]}`, http.StatusBadRequest},
		{"unknown field", "", `{"order":["x"]}`, http.StatusBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, _ := newReorderServer(t)
			if status := postReorder(t, srv.URL, tt.origin, tt.body); status != tt.want {
				t.Errorf("status %d, want %d", status, tt.want)
			}
			if got := waitingOrder(dashState(t, srv.URL)); got != "first,second,third" {
				t.Errorf("a refused request changed the line to %s", got)
			}
		})
	}
}
