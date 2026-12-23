package checknames

import (
	"fmt"
	"path"
	"strings"
)

// SuiteFiles says which changed files run a suite. pre-commit decides by it,
// keys a suite's recorded passes by it, and the dashboard explains by it, so
// the three always agree.
type SuiteFiles struct {
	// Paths are the suite's directories, and files by exact path.
	Paths []string
	// Ignore are patterns of files under those directories that do not count:
	//
	//	*.md          a file name, in any directory (path.Match)
	//	.changelog/   a directory of that name, wherever it is, with its content
	//	docs/api/     a directory by its path from the repository's root
	//	docs/*.txt    a file by its path from the root (path.Match)
	//
	// A file that Paths lists by its own path always counts.
	Ignore []string
}

// ValidateIgnore rejects a pattern that could never match, or would match
// everything.
func ValidateIgnore(patterns []string) error {
	for _, pattern := range patterns {
		if strings.Trim(pattern, "/* ") == "" || strings.HasPrefix(pattern, "/") {
			return fmt.Errorf("ignore: %q is not a file name, a folder/ or a path from the repository's root", pattern)
		}
		if strings.Contains(pattern, "**") {
			return fmt.Errorf("ignore: %q: ** is not supported; a pattern without a slash matches in every directory", pattern)
		}
		if _, err := path.Match(strings.TrimSuffix(pattern, "/"), "x"); err != nil {
			return fmt.Errorf("ignore: %q: %w", pattern, err)
		}
	}
	return nil
}

// Match returns the path of Paths that file belongs to ("" when none), and
// whether Ignore leaves the file out.
func (s SuiteFiles) Match(file string) (listed string, ignored bool) {
	for _, candidate := range s.Paths {
		if file == strings.TrimSuffix(candidate, "/") {
			return candidate, false
		}
		if listed == "" && PathsMatch([]string{candidate}, file) {
			listed = candidate
		}
	}
	return listed, listed != "" && s.ignores(file)
}

func (s SuiteFiles) ignores(file string) bool {
	for _, pattern := range s.Ignore {
		if ignoreMatches(pattern, file) {
			return true
		}
	}
	return false
}

func ignoreMatches(pattern, file string) bool {
	if dir, ok := strings.CutSuffix(pattern, "/"); ok {
		if strings.Contains(dir, "/") {
			return strings.HasPrefix(file, pattern)
		}
		parents := strings.Split(path.Dir(file), "/")
		for _, parent := range parents {
			if matched, _ := path.Match(dir, parent); matched {
				return true
			}
		}
		return false
	}
	name := file
	if !strings.Contains(pattern, "/") {
		name = path.Base(file)
	}
	matched, _ := path.Match(pattern, name)
	return matched
}

// PathCount is how many changed files belong to one of a suite's paths.
type PathCount struct {
	Path  string
	Files int
}

// Reason is why a suite runs for some changed files, or does not.
type Reason struct {
	Counts  []PathCount // in the order of the suite's paths
	Ignored int
	// Unused counts files the suite was found not to use.
	Unused int
}

// Reason counts files by the suite's paths.
func (s SuiteFiles) Reason(files []string) Reason {
	var reason Reason
	counts := map[string]int{}
	for _, file := range files {
		listed, ignored := s.Match(file)
		switch {
		case ignored:
			reason.Ignored++
		case listed != "":
			counts[listed]++
		}
	}
	for _, listed := range s.Paths {
		if n := counts[listed]; n > 0 {
			reason.Counts = append(reason.Counts, PathCount{Path: listed, Files: n})
			delete(counts, listed)
		}
	}
	return reason
}

// Runs reports whether any file counts.
func (r Reason) Runs() bool { return len(r.Counts) > 0 }

// String is the reason in words: "apps/mobile (4 files), package.json; 5
// ignored", or "no matching files".
func (r Reason) String() string {
	parts := make([]string, 0, len(r.Counts))
	for _, count := range r.Counts {
		name := strings.TrimSuffix(count.Path, "/")
		switch {
		case count.Files > 1:
			name += fmt.Sprintf(" (%d files)", count.Files)
		case path.Ext(name) == "" || name != count.Path:
			name += " (1 file)"
		}
		parts = append(parts, name)
	}
	text := strings.Join(parts, ", ")
	if text == "" {
		text = "no matching files"
	}
	var left []string
	if r.Unused > 0 {
		left = append(left, fmt.Sprintf("%d not used by it", r.Unused))
	}
	if r.Ignored > 0 {
		left = append(left, fmt.Sprintf("%d ignored", r.Ignored))
	}
	if len(left) > 0 {
		text += "; " + strings.Join(left, ", ")
	}
	return text
}
