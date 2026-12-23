package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// indexSnapshot is what the index held when the checks began.
type indexSnapshot struct {
	root  string
	files map[string]bool
}

// snapshotIndex reads the index of the repository in the working directory, or
// returns nil outside of one.
func snapshotIndex() *indexSnapshot {
	out, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return nil
	}
	root := strings.TrimSpace(string(out))
	files, err := indexedFiles(root)
	if err != nil {
		return nil
	}
	return &indexSnapshot{root: root, files: files}
}

// indexedFiles is every path in the index of the repository at root.
func indexedFiles(root string) (map[string]bool, error) {
	cmd := exec.Command("git", "ls-files", "-z")
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("list the staged files: %w", err)
	}
	files := map[string]bool{}
	for _, name := range strings.Split(string(out), "\x00") {
		if name != "" {
			files[name] = true
		}
	}
	return files, nil
}

// namedFiles is how many paths a refusal names.
const namedFiles = 5

// verify refuses the commit when something else wrote the index during the
// checks, which the commit would then record. The checks do stage files: ones
// they fixed or generated, and the removal of ones they deleted. What they never
// do is drop a file that is still there, or stage one that is not.
func (s *indexSnapshot) verify() error {
	if s == nil {
		return nil
	}
	now, err := indexedFiles(s.root)
	if err != nil {
		return err
	}
	var dropped, foreign []string
	for name := range s.files {
		if !now[name] && s.onDisk(name) {
			dropped = append(dropped, name)
		}
	}
	for name := range now {
		if !s.files[name] && !s.onDisk(name) {
			foreign = append(foreign, name)
		}
	}
	if len(dropped) == 0 && len(foreign) == 0 {
		return nil
	}
	var what []string
	if len(dropped) > 0 {
		what = append(what, fmt.Sprintf("%d file(s) that are still on disk are no longer in the index, so the commit would delete them (%s)", len(dropped), someOf(dropped)))
	}
	if len(foreign) > 0 {
		what = append(what, fmt.Sprintf("%d file(s) were staged that are not on disk (%s)", len(foreign), someOf(foreign)))
	}
	return fmt.Errorf("the staged files changed while the checks ran, and not by pre-commit: %s. "+
		"Nothing was committed. Look at git status; `git read-tree HEAD` and then staging your changes again restores the index from the files on disk",
		strings.Join(what, "; "))
}

func (s *indexSnapshot) onDisk(name string) bool {
	_, err := os.Lstat(filepath.Join(s.root, filepath.FromSlash(name)))
	return err == nil
}

// someOf names the first few of names.
func someOf(names []string) string {
	slices.Sort(names)
	if len(names) <= namedFiles {
		return strings.Join(names, ", ")
	}
	return strings.Join(names[:namedFiles], ", ") + ", …"
}
