package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// setupCommand returns the command that runs the setup script at path.
//
// Windows starts only its own executables: it knows neither a shell script nor
// a "#!" line, so starting one directly fails and no commit could be queued
// there. Such a script goes to the bash that Git for Windows installs, the one
// git runs hooks with.
func setupCommand(path string) (*exec.Cmd, error) {
	if runtime.GOOS != "windows" || !isShellScript(path) {
		return exec.Command(path), nil
	}
	bash, err := findWindowsBash(gitExecPath, isFile, exec.LookPath)
	if err != nil {
		return nil, err
	}
	return exec.Command(bash, filepath.ToSlash(path)), nil
}

// isShellScript reports whether path is a script for a shell: named .sh or
// .bash, or starting with a "#!" line that names one.
func isShellScript(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".sh", ".bash":
		return true
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	first, _, _ := strings.Cut(string(content), "\n")
	return strings.HasPrefix(first, "#!") && strings.HasSuffix(strings.TrimSpace(first), "sh")
}

// findWindowsBash finds the bash of the Git for Windows installation, from the
// folder git keeps its own programs in: <root>/mingw64/libexec/git-core, with
// bash in <root>/bin or <root>/usr/bin. Only without one does it take bash from
// PATH, where Windows' own System32 bash can come first: that one starts WSL,
// which sees other paths and another git.
func findWindowsBash(execPath func() (string, error), isFile func(string) bool, lookPath func(string) (string, error)) (string, error) {
	if dir, err := execPath(); err == nil {
		root := strings.TrimSuffix(filepath.ToSlash(strings.TrimSpace(dir)), "/")
		for range 3 {
			root = root[:max(strings.LastIndex(root, "/"), 0)]
		}
		for _, candidate := range []string{root + "/bin/bash.exe", root + "/usr/bin/bash.exe"} {
			if root != "" && isFile(candidate) {
				return candidate, nil
			}
		}
	}
	bash, err := lookPath("bash")
	if err != nil {
		return "", fmt.Errorf("find bash to run it with (install Git for Windows): %w", err)
	}
	if strings.Contains(strings.ToLower(filepath.ToSlash(bash)), "/system32/") {
		return "", errors.New("the only bash on PATH is WSL's; install Git for Windows")
	}
	return bash, nil
}

func gitExecPath() (string, error) {
	return gitOutput(".", "--exec-path")
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
