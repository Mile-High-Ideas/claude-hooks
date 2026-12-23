package queuedash

import (
	"embed"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// embedded holds the page built into this binary: page/dist, which `just
// web-embed` copies from web/, or only the placeholder without it.
//
//go:embed all:page
var embedded embed.FS

const (
	pageIndex = "index.html"
	// pageBuiltAt is written by web/vite.config.ts: when the page was built, in
	// Unix seconds.
	pageBuiltAt = "built-at.txt"
)

// DefaultPageDir is where `just web` puts the page:
// ~/.local/share/commit-queue/dashboard. Empty without a home directory.
func DefaultPageDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".local", "share", "commit-queue", "dashboard")
}

// SetPageDir names a folder with a built page. It is served, without a
// restart, for as long as it is not older than the one in the binary.
func (d *Dashboard) SetPageDir(dir string) {
	d.pageDir = dir
}

// servePage serves the page's files. index.html is asked for again each time,
// so a reload shows a new build; its assets have their hash in their name.
func (d *Dashboard) servePage(w http.ResponseWriter, r *http.Request) {
	var builtIn fs.FS
	if sub, err := fs.Sub(embedded, "page/dist"); err == nil {
		builtIn = sub
	}
	page := choosePage(d.pageDir, builtIn)
	if page == nil {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		http.ServeFileFS(w, r, embedded, "page/placeholder.html")
		return
	}
	cache := "no-cache"
	if strings.HasPrefix(r.URL.Path, "/assets/") {
		cache = "public, max-age=31536000, immutable"
	}
	w.Header().Set("Cache-Control", cache)
	http.FileServerFS(page).ServeHTTP(w, r)
}

// choosePage picks the page built last, dir's or the binary's: a page someone
// built since the release, but not one that a later release has replaced. It is
// nil when neither is there.
func choosePage(dir string, builtIn fs.FS) fs.FS {
	var onDisk fs.FS
	if dir != "" {
		onDisk = os.DirFS(dir)
	}
	switch {
	case !hasPage(onDisk) && !hasPage(builtIn):
		return nil
	case !hasPage(onDisk):
		return builtIn
	case !hasPage(builtIn):
		return onDisk
	case builtAt(builtIn) > builtAt(onDisk):
		return builtIn
	default:
		return onDisk
	}
}

func hasPage(page fs.FS) bool {
	if page == nil {
		return false
	}
	info, err := fs.Stat(page, pageIndex)
	return err == nil && !info.IsDir()
}

// builtAt is when page was built, or 0 when it does not say.
func builtAt(page fs.FS) int64 {
	text, err := fs.ReadFile(page, pageBuiltAt)
	if err != nil {
		return 0
	}
	seconds, err := strconv.ParseInt(strings.TrimSpace(string(text)), 10, 64)
	if err != nil {
		return 0
	}
	return seconds
}
