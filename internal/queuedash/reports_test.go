package queuedash

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const reportRunID = "camcoapp-09f93747/gate-fix@1796077584000"

// writeReportTree lays out a report folder the way pre-commit writes one,
// plus a copied e2e screenshot.
func writeReportTree(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "analysis-reports", "feat-x_20261130_153931")
	files := map[string]string{
		"lint/portal/fullreport.txt":                        "lint ok\n",
		"e2e/portal/fullreport.txt":                         "Result: FAILED\n",
		"e2e/portal/findings.txt":                           "1 failed\n",
		"e2e/portal/artifacts/test-results/a/failed-1.png":  "\x89PNG",
		"test-substance/fullreport.txt":                     "fine\n",
		"e2e/portal/artifacts/playwright-report/index.html": "<html></html>",
	}
	for rel, body := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestListReportsGroupsByCheckFindingsFirst(t *testing.T) {
	dir := writeReportTree(t)
	listing, err := ListReports(reportRunID, dir)
	if err != nil {
		t.Fatal(err)
	}
	if !listing.Exists {
		t.Fatal("listing.Exists = false")
	}
	var names []string
	for _, g := range listing.Groups {
		names = append(names, g.Name)
	}
	if got := strings.Join(names, ","); got != "e2e/portal,lint/portal,test-substance" {
		t.Fatalf("groups = %s", got)
	}
	e2e := listing.Groups[0]
	if !e2e.Findings {
		t.Error("e2e/portal has findings.txt but Findings = false")
	}
	var paths []string
	kinds := map[string]ReportFileKind{}
	for _, f := range e2e.Files {
		paths = append(paths, f.Path)
		kinds[f.Path] = f.Kind
	}
	want := "e2e/portal/findings.txt,e2e/portal/fullreport.txt," +
		"e2e/portal/artifacts/playwright-report/index.html,e2e/portal/artifacts/test-results/a/failed-1.png"
	if got := strings.Join(paths, ","); got != want {
		t.Errorf("e2e files =\n %s\nwant\n %s", got, want)
	}
	if kinds["e2e/portal/artifacts/test-results/a/failed-1.png"] != ReportImage {
		t.Error("png not an image")
	}
	if kinds["e2e/portal/artifacts/playwright-report/index.html"] != ReportHTML {
		t.Error("index.html not html")
	}
	if listing.Groups[1].Findings {
		t.Error("lint/portal has no findings.txt but Findings = true")
	}
}

func TestListReportsMissingFolder(t *testing.T) {
	listing, err := ListReports(reportRunID, filepath.Join(t.TempDir(), "gone"))
	if err != nil {
		t.Fatal(err)
	}
	if listing.Exists || len(listing.Groups) != 0 {
		t.Errorf("listing = %+v, want empty and not existing", listing)
	}
}

func TestResolveReportFileStaysInside(t *testing.T) {
	dir := writeReportTree(t)
	outside := filepath.Join(filepath.Dir(dir), "secret.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "link.txt")); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		rel string
		ok  bool
	}{
		{"lint/portal/fullreport.txt", true},
		{"lint/../lint/portal/fullreport.txt", true},
		{"../secret.txt", false},
		{"lint/../../secret.txt", false},
		{"/etc/passwd", false},
		{"link.txt", false},
		{"", false},
		{"nope.txt", false},
	}
	for _, tt := range tests {
		_, err := resolveReportFile(dir, tt.rel)
		if (err == nil) != tt.ok {
			t.Errorf("resolveReportFile(%q) err = %v, want ok=%v", tt.rel, err, tt.ok)
		}
	}
}

func newReportsServer(t *testing.T, reportDir *string) *httptest.Server {
	t.Helper()
	history, err := OpenHistory(filepath.Join(t.TempDir(), "history.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	finished := int64(1796077600000)
	if _, err := history.Upsert(Run{ID: reportRunID, Name: "gate-fix", State: StateFinished, FinishedAt: &finished, ReportDir: reportDir}); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(NewDashboard(nil, history, 2, 20).Handler())
	t.Cleanup(srv.Close)
	return srv
}

func get(t *testing.T, rawURL, host string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	if host != "" {
		req.Host = host
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	return resp, string(body)
}

func reportFileURL(base, id, rel string) string {
	return base + ReportsPrefix + url.PathEscape(id) + "/" + rel
}

func TestReportsEndpoints(t *testing.T) {
	dir := writeReportTree(t)
	srv := newReportsServer(t, &dir)

	resp, body := get(t, srv.URL+"/api/runs/reports?id="+url.QueryEscape(reportRunID), "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list = %d %s", resp.StatusCode, body)
	}
	var listing ReportListing
	if err := json.Unmarshal([]byte(body), &listing); err != nil {
		t.Fatal(err)
	}
	if !listing.Exists || len(listing.Groups) != 3 || listing.Dir != dir {
		t.Fatalf("listing = %+v", listing)
	}

	resp, body = get(t, reportFileURL(srv.URL, reportRunID, "e2e/portal/findings.txt"), "")
	if resp.StatusCode != http.StatusOK || body != "1 failed\n" {
		t.Fatalf("file = %d %q", resp.StatusCode, body)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "text/plain; charset=utf-8" {
		t.Errorf("Content-Type = %q", ct)
	}
	if csp := resp.Header.Get("Content-Security-Policy"); !strings.HasPrefix(csp, "sandbox") {
		t.Errorf("Content-Security-Policy = %q, want a sandbox", csp)
	}

	resp, _ = get(t, reportFileURL(srv.URL, reportRunID, "e2e/portal/artifacts/test-results/a/failed-1.png"), "")
	if ct := resp.Header.Get("Content-Type"); ct != "image/png" {
		t.Errorf("png Content-Type = %q", ct)
	}

	// A suffix range reads the tail of a long report.
	req, _ := http.NewRequest(http.MethodGet, reportFileURL(srv.URL, reportRunID, "e2e/portal/fullreport.txt"), nil)
	req.Header.Set("Range", "bytes=-7")
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	tail, _ := io.ReadAll(r.Body)
	_ = r.Body.Close()
	if r.StatusCode != http.StatusPartialContent || string(tail) != "FAILED\n" {
		t.Errorf("range = %d %q", r.StatusCode, tail)
	}
}

func TestReportsRefusals(t *testing.T) {
	dir := writeReportTree(t)
	srv := newReportsServer(t, &dir)
	tests := []struct {
		name string
		url  string
		host string
		want int
	}{
		{"unknown run list", srv.URL + "/api/runs/reports?id=nope", "", http.StatusNotFound},
		{"unknown run file", reportFileURL(srv.URL, "nope", "x.txt"), "", http.StatusNotFound},
		{"escape", reportFileURL(srv.URL, reportRunID, "..%2Fsecret.txt"), "", http.StatusNotFound},
		{"missing file", reportFileURL(srv.URL, reportRunID, "nope.txt"), "", http.StatusNotFound},
		{"rebound host", reportFileURL(srv.URL, reportRunID, "e2e/portal/findings.txt"), "evil.example:4180", http.StatusForbidden},
		{"rebound host list", srv.URL + "/api/runs/reports?id=x", "evil.example", http.StatusForbidden},
		{"localhost", reportFileURL(srv.URL, reportRunID, "e2e/portal/findings.txt"), "localhost:4180", http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp, body := get(t, tt.url, tt.host)
			if resp.StatusCode != tt.want {
				t.Errorf("status = %d (%s), want %d", resp.StatusCode, body, tt.want)
			}
		})
	}
}

func TestReportsRunWithoutReportDir(t *testing.T) {
	srv := newReportsServer(t, nil)
	resp, body := get(t, srv.URL+"/api/runs/reports?id="+url.QueryEscape(reportRunID), "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list = %d %s", resp.StatusCode, body)
	}
	if !strings.Contains(body, `"exists":false`) {
		t.Errorf("body = %s, want exists false", body)
	}
}

func TestReportDirOf(t *testing.T) {
	str := func(s string) *string { return &s }
	tests := []struct {
		name     string
		path     *string
		worktree *string
		want     string
	}{
		{"relative under worktree", str("analysis-reports/feat-x_20261130_153931"), str("/w/camcoapp"), "/w/camcoapp/analysis-reports/feat-x_20261130_153931"},
		{"absolute", str("/r/feat-x_20261130_153931/"), str("/w/camcoapp"), "/r/feat-x_20261130_153931"},
		{"no worktree", str("analysis-reports/x"), nil, "<nil>"},
		{"no report", nil, str("/w"), "<nil>"},
	}
	for _, tt := range tests {
		got := reportDirOf(ParsedLog{ReportPath: tt.path, Worktree: tt.worktree})
		if strOrNil(got) != tt.want {
			t.Errorf("%s: reportDirOf = %q, want %q", tt.name, strOrNil(got), tt.want)
		}
	}
}

func TestParseLogReportPath(t *testing.T) {
	log := ParseLog("[run-commit] queued at 1796077584 pid 1 on feat/x in /w/camcoapp\n" +
		"📁 Reports will be written to: analysis-reports/feat-x_20261130_153931\n")
	assertStr(t, "ReportPath", log.ReportPath, "analysis-reports/feat-x_20261130_153931")
	assertStr(t, "ReportSlug", log.ReportSlug, "feat-x")
	run := BuildRun(RunInput{Name: "x", Text: "[run-commit] queued at 1796077584 pid 1 on feat/x in /w/camcoapp\n" +
		"📁 Reports will be written to: analysis-reports/feat-x_20261130_153931\n", LogMtimeMs: 1796077590000, NowMs: 1796077590000,
		IsRunnerAlive: func(int) bool { return true }})
	assertStr(t, "Run.ReportDir", run.ReportDir, "/w/camcoapp/analysis-reports/feat-x_20261130_153931")
}
