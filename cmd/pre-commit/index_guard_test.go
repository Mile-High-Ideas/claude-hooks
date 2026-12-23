package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// guardedRepo is a repository with files a.txt to e.txt committed, in the
// working directory.
func guardedRepo(t *testing.T) (git func(args ...string)) {
	t.Helper()
	newE2ERepo(t)
	git = func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	for _, name := range []string{"a", "b", "c", "d", "e"} {
		writeFile(t, name+".txt", name)
	}
	git("add", ".")
	return git
}

func TestTheChecksOwnStagingIsNoReasonToRefuse(t *testing.T) {
	git := guardedRepo(t)
	before := snapshotIndex()
	if before == nil || !before.files["a.txt"] {
		t.Fatalf("snapshot = %+v, want the staged files", before)
	}
	// Fixed, generated and deleted by a check.
	writeFile(t, "a.txt", "fixed")
	writeFile(t, filepath.Join("generated", "new name.txt"), "new")
	if err := os.Remove("b.txt"); err != nil {
		t.Fatal(err)
	}
	git("add", "-A")
	if err := before.verify(); err != nil {
		t.Errorf("refused: %v", err)
	}
}

func TestAnIndexThatLostFilesRefusesTheCommit(t *testing.T) {
	git := guardedRepo(t)
	before := snapshotIndex()
	git("rm", "-q", "--cached", "-r", ".")
	err := before.verify()
	if err == nil {
		t.Fatal("every file left the index, and the commit goes ahead")
	}
	if want := fmt.Sprintf("%d file(s) that are still on disk are no longer in the index", len(before.files)); !strings.Contains(err.Error(), want) {
		t.Errorf("err = %v, want %q", err, want)
	}
}

// The index of 2026-12-23: another repository's files, none of them here.
func TestAnotherRepositorysIndexRefusesTheCommit(t *testing.T) {
	git := guardedRepo(t)
	before := snapshotIndex()
	writeFile(t, "logging.cc", "glog")
	git("add", "logging.cc")
	if err := os.Remove("logging.cc"); err != nil {
		t.Fatal(err)
	}
	err := before.verify()
	if err == nil || !strings.Contains(err.Error(), "1 file(s) were staged that are not on disk (logging.cc)") {
		t.Errorf("err = %v, want logging.cc named", err)
	}
}

func TestOutsideARepositoryThereIsNothingToGuard(t *testing.T) {
	var none *indexSnapshot
	if err := none.verify(); err != nil {
		t.Errorf("err = %v", err)
	}
}
