package queuedash

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// maxReportFiles bounds one listing; a report folder holds a few dozen
// files, plus whatever artifacts an e2e suite copied in.
const maxReportFiles = 2000

// ReportFileKind is how the page shows a report file.
type ReportFileKind string

// Report file kinds.
const (
	ReportText  ReportFileKind = "text"
	ReportImage ReportFileKind = "image"
	ReportHTML  ReportFileKind = "html"
	ReportVideo ReportFileKind = "video"
	ReportOther ReportFileKind = "other"
)

// ReportFile is one file of a run's report folder.
type ReportFile struct {
	// Path is relative to the report folder, with forward slashes.
	Path string         `json:"path"`
	Size int64          `json:"size"`
	Kind ReportFileKind `json:"kind"`
}

// ReportGroup is one check's folder: the files under one top-level
// subfolder (lint/portal, e2e/mobile, test-substance).
type ReportGroup struct {
	Name string `json:"name"`
	// Findings is whether the check wrote findings.txt, which it does only
	// when something blocked the commit.
	Findings bool         `json:"findings"`
	Files    []ReportFile `json:"files"`
}

// ReportListing is a run's report folder as the page shows it.
type ReportListing struct {
	RunID  string        `json:"runId"`
	Dir    string        `json:"dir"`
	Exists bool          `json:"exists"`
	Groups []ReportGroup `json:"groups"`
	// Truncated is set when the folder held more than maxReportFiles.
	Truncated bool `json:"truncated"`
}

var errNoReport = errors.New("run has no report folder")

// ListReports walks dir and groups its files by check folder. A missing
// folder (a worktree since deleted) lists as not existing, not an error.
func ListReports(runID, dir string) (ReportListing, error) {
	listing := ReportListing{RunID: runID, Dir: dir, Groups: []ReportGroup{}}
	info, err := os.Stat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return listing, nil
	}
	if err != nil {
		return listing, fmt.Errorf("stat report folder: %w", err)
	}
	if !info.IsDir() {
		return listing, nil
	}
	listing.Exists = true
	var files []ReportFile
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() || !d.Type().IsRegular() {
			return nil
		}
		if len(files) >= maxReportFiles {
			listing.Truncated = true
			return filepath.SkipAll
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		files = append(files, ReportFile{Path: rel, Size: info.Size(), Kind: reportKind(rel)})
		return nil
	})
	if err != nil {
		return listing, fmt.Errorf("walk report folder: %w", err)
	}
	listing.Groups = groupReports(withoutMoved(files))
	return listing, nil
}

// groupReports groups files by the folder that holds the check's report:
// the folder of each findings.txt or fullreport.txt, and for anything
// deeper (e2e artifacts), the nearest such folder above it. The parts of a split
// run count as one report (checkPath).
func groupReports(files []ReportFile) []ReportGroup {
	checkDirs := map[string]bool{}
	for _, f := range files {
		check := checkPath(f.Path)
		base := path.Base(check)
		if base == "fullreport.txt" || base == "findings.txt" {
			checkDirs[path.Dir(check)] = true
		}
	}
	byName := map[string]*ReportGroup{}
	for _, f := range files {
		name := groupOf(checkPath(f.Path), checkDirs)
		g := byName[name]
		if g == nil {
			g = &ReportGroup{Name: name}
			byName[name] = g
		}
		if checkPath(f.Path) == joinRel(name, "findings.txt") {
			g.Findings = true
		}
		g.Files = append(g.Files, f)
	}
	groups := make([]ReportGroup, 0, len(byName))
	for _, g := range byName {
		sort.Slice(g.Files, func(i, j int) bool {
			return fileRank(g.Files[i].Path, g.Name) < fileRank(g.Files[j].Path, g.Name) ||
				fileRank(g.Files[i].Path, g.Name) == fileRank(g.Files[j].Path, g.Name) && g.Files[i].Path < g.Files[j].Path
		})
		groups = append(groups, *g)
	}
	sort.Slice(groups, func(i, j int) bool {
		if groups[i].Findings != groups[j].Findings {
			return groups[i].Findings
		}
		return groups[i].Name < groups[j].Name
	})
	return groups
}

// groupOf is the nearest check folder holding rel, or its top-level folder.
func groupOf(rel string, checkDirs map[string]bool) string {
	for dir := path.Dir(rel); dir != "."; dir = path.Dir(dir) {
		if checkDirs[dir] {
			return dir
		}
	}
	if top, _, found := strings.Cut(rel, "/"); found {
		return top
	}
	return "."
}

func joinRel(dir, name string) string {
	if dir == "." {
		return name
	}
	return dir + "/" + name
}

// fileRank lists findings first, then the full report, then artifacts.
func fileRank(rel, group string) int {
	switch checkPath(rel) {
	case joinRel(group, "findings.txt"):
		return 0
	case joinRel(group, "fullreport.txt"):
		return 1
	}
	return 2
}

// reportKind picks how the page shows a file from its extension.
func reportKind(rel string) ReportFileKind {
	switch strings.ToLower(path.Ext(rel)) {
	case ".txt", ".log", ".json", ".md", ".xml", ".yaml", ".yml", ".csv", ".out":
		return ReportText
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg":
		return ReportImage
	case ".html", ".htm":
		return ReportHTML
	case ".webm", ".mp4", ".mov":
		return ReportVideo
	}
	return ReportOther
}

// resolveReportFile returns the absolute path of rel inside dir, refusing
// anything that leaves dir, through ".." or a symlink.
func resolveReportFile(dir, rel string) (string, error) {
	if rel == "" || strings.HasPrefix(rel, "/") || strings.Contains(rel, "\\") {
		return "", fmt.Errorf("bad report path %q", rel)
	}
	clean := path.Clean(rel)
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("bad report path %q", rel)
	}
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", fmt.Errorf("report folder: %w", err)
	}
	full, err := filepath.EvalSymlinks(filepath.Join(root, filepath.FromSlash(clean)))
	if err != nil {
		return "", fmt.Errorf("report file: %w", err)
	}
	inside, err := filepath.Rel(root, full)
	if err != nil || inside == ".." || strings.HasPrefix(inside, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("report path %q leaves the report folder", rel)
	}
	return full, nil
}
