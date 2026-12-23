package queuedash

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func builtPage(name, builtAt string) fstest.MapFS {
	page := fstest.MapFS{"index.html": {Data: []byte(name)}}
	if builtAt != "" {
		page["built-at.txt"] = &fstest.MapFile{Data: []byte(builtAt)}
	}
	return page
}

func writePage(t *testing.T, page fstest.MapFS) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, page); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestThePageBuiltLastIsServed(t *testing.T) {
	tests := []struct {
		name    string
		onDisk  fstest.MapFS
		builtIn fstest.MapFS
		want    string
	}{
		{"neither", nil, nil, ""},
		{"only in the binary", nil, builtPage("binary", "100"), "binary"},
		{"only on disk", builtPage("disk", "100"), nil, "disk"},
		{"disk is newer", builtPage("disk", "200\n"), builtPage("binary", "100"), "disk"},
		{"a later release", builtPage("disk", "100"), builtPage("binary", "200"), "binary"},
		{"the same build", builtPage("disk", "100"), builtPage("binary", "100"), "disk"},
		{"disk does not say when", builtPage("disk", ""), builtPage("binary", "100"), "binary"},
		{"disk is garbled", builtPage("disk", "soon"), builtPage("binary", "100"), "binary"},
		{"a folder without a page", fstest.MapFS{"notes.txt": {Data: []byte("x")}}, builtPage("binary", "100"), "binary"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := ""
			if tt.onDisk != nil {
				dir = writePage(t, tt.onDisk)
			}
			var builtIn fs.FS
			if tt.builtIn != nil {
				builtIn = tt.builtIn
			}
			got := ""
			if page := choosePage(dir, builtIn); page != nil {
				index, err := fs.ReadFile(page, "index.html")
				if err != nil {
					t.Fatal(err)
				}
				got = string(index)
			}
			if got != tt.want {
				t.Errorf("served %q, want %q", got, tt.want)
			}
		})
	}
}

func getPage(d *Dashboard, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	d.Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
	return w
}

// A page built while the server runs shows on the next reload.
func TestAPageOnDiskNeedsNoRestart(t *testing.T) {
	// Later than any page this test binary may have built in.
	page := builtPage("first", "99999999999")
	page["assets/index-abc.js"] = &fstest.MapFile{Data: []byte("code")}
	dir := writePage(t, page)
	d := NewDashboard(nil, nil, 2, 50)
	d.SetPageDir(dir)

	first := getPage(d, "/")
	if first.Code != http.StatusOK || first.Body.String() != "first" || first.Header().Get("Cache-Control") != "no-cache" {
		t.Errorf("/ = %d %q, Cache-Control %q", first.Code, first.Body, first.Header().Get("Cache-Control"))
	}
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("second"), 0o644); err != nil {
		t.Fatal(err)
	}
	if second := getPage(d, "/"); second.Body.String() != "second" {
		t.Errorf("after a new build / = %q", second.Body)
	}
	asset := getPage(d, "/assets/index-abc.js")
	if asset.Code != http.StatusOK || !strings.Contains(asset.Header().Get("Cache-Control"), "immutable") {
		t.Errorf("asset = %d, Cache-Control %q", asset.Code, asset.Header().Get("Cache-Control"))
	}
	if missing := getPage(d, "/nope"); missing.Code != http.StatusNotFound {
		t.Errorf("/nope = %d, want 404", missing.Code)
	}
}
