package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestKeepMessageFiles(t *testing.T) {
	worktree := t.TempDir()
	writeFile(t, filepath.Join(worktree, "msg.txt"), "fix: a\n\nbody\n")
	writeFile(t, filepath.Join(worktree, "more.txt"), "more\n")
	writeFile(t, filepath.Join(worktree, "blank.txt"), " \n\n")
	absolute := filepath.Join(worktree, "msg.txt")
	prefix := filepath.Join(t.TempDir(), "run.msg")

	tests := []struct {
		name    string
		args    []string
		want    []string
		copies  int
		wantErr string
	}{
		{"no file", []string{"-m", "fix: a"}, []string{"-m", "fix: a"}, 0, ""},
		{"-F", []string{"-q", "-F", absolute}, []string{"-q", "-F", prefix}, 1, ""},
		{"relative to the worktree", []string{"-F", "msg.txt"}, []string{"-F", prefix}, 1, ""},
		{"--file", []string{"--file", absolute}, []string{"--file", prefix}, 1, ""},
		{"--file=", []string{"--file=" + absolute}, []string{"--file=" + prefix}, 1, ""},
		{"attached to -F", []string{"-F" + absolute}, []string{"-F" + prefix}, 1, ""},
		{"two files", []string{"-F", "msg.txt", "-F", "more.txt"}, []string{"-F", prefix, "-F", prefix + "-2"}, 2, ""},
		{"a message that looks like the flag", []string{"-m", "-F", "a.txt"}, []string{"-m", "-F", "a.txt"}, 0, ""},
		{"a path after --", []string{"-m", "x", "--", "-F"}, []string{"-m", "x", "--", "-F"}, 0, ""},
		{"empty, which is asked for", []string{"--allow-empty-message", "-F", "blank.txt"}, []string{"--allow-empty-message", "-F", prefix}, 1, ""},
		{"missing", []string{"-F", "gone.txt"}, nil, 0, "does not exist: " + filepath.Join(worktree, "gone.txt")},
		{"empty", []string{"-F", "blank.txt"}, nil, 0, "is empty: "},
		{"the second one missing", []string{"-F", "msg.txt", "-F", "gone.txt"}, nil, 0, "does not exist"},
		{"standard input", []string{"-F", "-"}, nil, 0, "standard input"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, copies, err := keepMessageFiles(tt.args, worktree, prefix)
			defer copies.remove()
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Errorf("err = %v, want %q", err, tt.wantErr)
				}
				if left, _ := filepath.Glob(prefix + "*"); len(left) != 0 {
					t.Errorf("copies left behind: %v", left)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if strings.Join(got, "|") != strings.Join(tt.want, "|") || len(copies.paths) != tt.copies {
				t.Errorf("args %q with %d copies, want %q with %d", got, len(copies.paths), tt.want, tt.copies)
			}
		})
	}
}

// The message file is gone by the time the checks have passed, as a cleaned-up
// temporary one is; the commit is made with it all the same.
func TestRunKeepsItsMessageWhenTheFileGoes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell hook")
	}
	state := isolate(t)
	commitIdentity(t)
	repo := newRepo(t)
	message := filepath.Join(t.TempDir(), "msg.txt")
	writeFile(t, message, "feat: kept message\n\nwith a body\n")
	hook := filepath.Join(repo, ".git", "hooks", "pre-commit")
	writeFile(t, hook, "#!/bin/sh\nrm '"+message+"'\n")
	if err := os.Chmod(hook, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(repo, "a.txt"), "a\n")
	git(t, repo, "add", "a.txt")

	if code := runCommit("kept", repo, []string{"-F", message}, 0, runOptions{}); code != 0 {
		log, _ := runResult(t, state, repo, "kept")
		t.Fatalf("runCommit = %d, want 0:\n%s", code, log)
	}
	if got := git(t, repo, "log", "-1", "--format=%B"); got != "feat: kept message\n\nwith a body" {
		t.Errorf("message = %q", got)
	}
	if left, _ := filepath.Glob(filepath.Join(state, "runs", "*", "kept.msg*")); len(left) != 0 {
		t.Errorf("the copy was left behind: %v", left)
	}
}

func TestRunRefusesAMissingMessageFileAtOnce(t *testing.T) {
	state := isolate(t)
	commitIdentity(t)
	repo := newRepo(t)
	missing := filepath.Join(t.TempDir(), "gone.txt")
	if code := runCommit("no-message", repo, []string{"-F", missing}, 0, runOptions{}); code != 1 {
		t.Errorf("runCommit = %d, want 1", code)
	}
	log, exit := runResult(t, state, repo, "no-message")
	if exit != "1" || !strings.Contains(log, "the message file does not exist: "+missing) {
		t.Errorf("exit %q, log:\n%s", exit, log)
	}
	if strings.Contains(log, "queued at") || strings.Contains(log, "holds slot") {
		t.Errorf("the run was queued all the same:\n%s", log)
	}
}
