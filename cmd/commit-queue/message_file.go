package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// messageFiles is a run's own copies of the files its message is read from.
type messageFiles struct {
	paths []string
}

// remove deletes the copies.
func (m messageFiles) remove() {
	for _, path := range m.paths {
		_ = os.Remove(path)
	}
}

// keepMessageFiles copies each file args give git commit with -F/--file to
// prefix, prefix-2 and so on, and returns args reading those instead. Git
// reads the file only after the checks, by when a temporary one may be gone.
// It fails for a file that is missing, or that holds no message. Paths are
// relative to worktree, where git runs.
func keepMessageFiles(args []string, worktree, prefix string) ([]string, messageFiles, error) {
	kept := slices.Clone(args)
	var copies messageFiles
	mayBeEmpty := slices.Contains(args, "--allow-empty-message")
	for _, at := range messageFileArgs(args) {
		content, err := readMessage(at.path, worktree, mayBeEmpty)
		if err != nil {
			copies.remove()
			return nil, messageFiles{}, err
		}
		path := prefix
		if n := len(copies.paths); n > 0 {
			path = fmt.Sprintf("%s-%d", prefix, n+1)
		}
		copies.paths = append(copies.paths, path)
		if err := os.WriteFile(path, content, 0o600); err != nil {
			copies.remove()
			return nil, messageFiles{}, fmt.Errorf("keep a copy of the message: %w", err)
		}
		kept[at.index] = at.flag + path
	}
	return kept, copies, nil
}

// readMessage reads the message file path, as git would from worktree.
func readMessage(path, worktree string, mayBeEmpty bool) ([]byte, error) {
	if path == "-" {
		return nil, errors.New("the message cannot come from standard input (-F -): the commit is made later, without it. Write it to a file")
	}
	full := path
	if !filepath.IsAbs(full) {
		full = filepath.Join(worktree, full)
	}
	content, err := os.ReadFile(full)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("the message file does not exist: %s", full)
	}
	if err != nil {
		return nil, fmt.Errorf("the message file cannot be read: %w", err)
	}
	if !mayBeEmpty && strings.TrimSpace(string(content)) == "" {
		return nil, fmt.Errorf("the message file is empty: %s", full)
	}
	return content, nil
}

// messageFileArg is where args name a message file: args[index] is flag
// followed by path. flag is empty when the path is an argument of its own.
type messageFileArg struct {
	index int
	flag  string
	path  string
}

// messageFileArgs finds the message files of git commit's args, in the forms
// commitHeader knows.
func messageFileArgs(args []string) []messageFileArg {
	var found []messageFileArg
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--":
			return found
		case arg == "-m" || arg == "--message":
			i++ // Its value may look like a flag.
		case arg == "-F" || arg == "--file":
			if i++; i < len(args) {
				found = append(found, messageFileArg{index: i, path: args[i]})
			}
		case strings.HasPrefix(arg, "--file="):
			found = append(found, messageFileArg{index: i, flag: "--file=", path: strings.TrimPrefix(arg, "--file=")})
		case strings.HasPrefix(arg, "-F"):
			found = append(found, messageFileArg{index: i, flag: "-F", path: arg[2:]})
		}
	}
	return found
}
