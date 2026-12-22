package queuedash

import (
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestDashboardServesItsVersionAndChangelog(t *testing.T) {
	f := newQueueFixture(t)
	history, err := OpenHistory(filepath.Join(t.TempDir(), "history.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	dash := NewDashboard(NewCollector(f.queue, history, f.alive), history, 2, 20)
	installed := "v0.20261222.3"
	dash.SetVersion("v0.20261222.3", "# Changelog\n", func() string { return installed })
	srv := httptest.NewServer(dash.Handler())
	defer srv.Close()

	if got, want := dashState(t, srv.URL).Version, (VersionView{Running: "v0.20261222.3"}); got != want {
		t.Errorf("version = %+v, want %+v", got, want)
	}
	installed = "v0.20261222.4"
	if got, want := dashState(t, srv.URL).Version, (VersionView{Running: "v0.20261222.3", Installed: "v0.20261222.4"}); got != want {
		t.Errorf("version after an install = %+v, want %+v", got, want)
	}

	response, err := http.Get(srv.URL + "/api/changelog")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(response.Body)
	if err != nil || response.StatusCode != http.StatusOK || string(body) != "# Changelog\n" {
		t.Errorf("changelog = %d %q, %v", response.StatusCode, body, err)
	}
}
