package queuedash

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func writeReports(t *testing.T, dir string, files ...string) {
	t.Helper()
	for _, rel := range files {
		path := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(rel), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestWholeReportDir(t *testing.T) {
	tests := []struct{ name, dir, want string }{
		{"a run in one place", "/w/analysis-reports/x_1", "/w/analysis-reports/x_1"},
		{"a part of a run", "/w/analysis-reports/x_1/.parts/runner/HEAD_2", "/w/analysis-reports/x_1"},
		{"a name that only starts like it", "/w/.partsish/x_1", "/w/.partsish/x_1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := wholeReportDir(filepath.FromSlash(tt.dir)); got != filepath.FromSlash(tt.want) {
				t.Errorf("wholeReportDir(%q) = %q, want %q", tt.dir, got, tt.want)
			}
		})
	}
}

// A run split between this machine and a worker has a report for the checks of
// both. The iOS suite that failed here once had none, as only the worker's
// folder was read.
func TestASplitRunListsTheReportsOfAllItsParts(t *testing.T) {
	dir := t.TempDir()
	const ios = ".parts/mac-e2e/feat-x_3/e2e/mobile/findings.txt"
	writeReports(t, dir,
		".parts/mac/feat-x_2/convex-validation/fullreport.txt",
		ios,
		".parts/mac-e2e/feat-x_3/e2e/mobile/fullreport.txt",
		".parts/mac-e2e/feat-x_3/e2e/mobile/artifacts/a.png",
		".parts/runner/HEAD_4/lint/portal/fullreport.txt",
	)
	announced := filepath.Join(dir, ".parts", "runner", "HEAD_4")
	srv := newReportsServer(t, &announced)

	listing := listReports(t, srv.URL)
	var names []string
	for _, g := range listing.Groups {
		names = append(names, g.Name)
	}
	if want := []string{"e2e/mobile", "convex-validation", "lint/portal"}; !slices.Equal(names, want) {
		t.Fatalf("groups = %v, want %v", names, want)
	}
	mobile := listing.Groups[0]
	if !mobile.Findings || len(mobile.Files) != 3 || mobile.Files[0].Path != ios {
		t.Errorf("e2e/mobile = %+v, want its findings first and its artifact", mobile)
	}
	if resp, body := get(t, reportFileURL(srv.URL, reportRunID, ios), ""); resp.StatusCode != http.StatusOK || body != ios {
		t.Errorf("GET %s = %d %q", ios, resp.StatusCode, body)
	}
}

// While the hook moves the parts up, a check can be in both places.
func TestAReportThatIsBeingMovedIsListedOnce(t *testing.T) {
	dir := t.TempDir()
	writeReports(t, dir, "lint/portal/fullreport.txt", ".parts/runner/HEAD_4/lint/portal/fullreport.txt")
	listing, err := ListReports(reportRunID, dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(listing.Groups) != 1 || len(listing.Groups[0].Files) != 1 || listing.Groups[0].Files[0].Path != "lint/portal/fullreport.txt" {
		t.Errorf("groups = %+v, want lint/portal once, where it went", listing.Groups)
	}
}

func listReports(t *testing.T, base string) ReportListing {
	t.Helper()
	resp, body := get(t, base+"/api/runs/reports?id="+url.QueryEscape(reportRunID), "")
	var listing ReportListing
	if err := json.Unmarshal([]byte(body), &listing); err != nil {
		t.Fatalf("list = %d %s: %v", resp.StatusCode, body, err)
	}
	return listing
}
