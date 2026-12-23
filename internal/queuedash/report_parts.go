package queuedash

import (
	"path/filepath"
	"strings"
)

// partsFolder is where a commit whose checks run in several places keeps each
// place's reports while it runs, inside the run's report folder:
//
//	<report folder>/.parts/<part>/<branch>_<stamp>/<check>/fullreport.txt
//
// Its hook moves them up to <report folder>/<check> once every part is done. A
// commit that is stopped or fails before that leaves them where they are.
const partsFolder = ".parts"

// wholeReportDir is the report folder that dir, one part's, belongs to. Each
// part announces its own, and the last one announced is what the log says; the
// run's reports are those of all its parts.
func wholeReportDir(dir string) string {
	sep := string(filepath.Separator)
	if whole, _, isPart := strings.Cut(dir, sep+partsFolder+sep); isPart {
		return whole
	}
	return dir
}

// checkPath is a report file's path below the folder its part wrote to:
// lint/portal/fullreport.txt, wherever the part is. rel has forward slashes.
func checkPath(rel string) string {
	below, isPart := strings.CutPrefix(rel, partsFolder+"/")
	if !isPart {
		return rel
	}
	if pieces := strings.SplitN(below, "/", 3); len(pieces) == 3 {
		return pieces[2]
	}
	return rel
}

// withoutMoved leaves out the files of a part that are also in the report
// folder itself: the hook is moving them there right now.
func withoutMoved(files []ReportFile) []ReportFile {
	moved := map[string]bool{}
	for _, f := range files {
		if checkPath(f.Path) == f.Path {
			moved[f.Path] = true
		}
	}
	kept := files[:0]
	for _, f := range files {
		if check := checkPath(f.Path); check == f.Path || !moved[check] {
			kept = append(kept, f)
		}
	}
	return kept
}
