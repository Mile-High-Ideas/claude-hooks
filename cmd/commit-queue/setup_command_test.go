package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestFindWindowsBash(t *testing.T) {
	const gitDir = "C:/Program Files/Git/mingw64/libexec/git-core"
	tests := []struct {
		name     string
		execPath string
		files    []string
		onPath   string
		want     string
		wantErr  string
	}{
		{
			name:     "takes Git's bash before the one on PATH",
			execPath: gitDir + "\n",
			files:    []string{"C:/Program Files/Git/bin/bash.exe"},
			onPath:   "C:/Windows/System32/bash.exe",
			want:     "C:/Program Files/Git/bin/bash.exe",
		},
		{
			name:     "looks in usr/bin when bin has none",
			execPath: gitDir,
			files:    []string{"C:/Program Files/Git/usr/bin/bash.exe"},
			want:     "C:/Program Files/Git/usr/bin/bash.exe",
		},
		{
			name:     "falls back to PATH",
			execPath: gitDir,
			onPath:   "D:/msys64/usr/bin/bash.exe",
			want:     "D:/msys64/usr/bin/bash.exe",
		},
		{
			name:     "refuses the bash that starts WSL",
			execPath: gitDir,
			onPath:   "C:/WINDOWS/system32/bash.exe",
			wantErr:  "WSL",
		},
		{
			name:     "survives a short exec path",
			execPath: "git-core",
			files:    []string{"/bin/bash.exe"},
			wantErr:  "install Git for Windows",
		},
		{
			name:    "says what to install when there is no bash",
			wantErr: "install Git for Windows",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			execPath := func() (string, error) {
				if tt.execPath == "" {
					return "", errors.New("no git")
				}
				return tt.execPath, nil
			}
			exists := func(path string) bool {
				for _, file := range tt.files {
					if file == path {
						return true
					}
				}
				return false
			}
			lookPath := func(string) (string, error) {
				if tt.onPath == "" {
					return "", errors.New("not found")
				}
				return tt.onPath, nil
			}

			got, err := findWindowsBash(execPath, exists, lookPath)

			if got != tt.want {
				t.Errorf("findWindowsBash = %q, want %q", got, tt.want)
			}
			if tt.wantErr == "" && err != nil {
				t.Errorf("unexpected error: %v", err)
			}
			if tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Errorf("error = %v, want one with %q", err, tt.wantErr)
			}
		})
	}
}

func TestIsShellScript(t *testing.T) {
	tests := []struct {
		name, file, content string
		want                bool
	}{
		{"by extension", "setup.sh", "echo hi\n", true},
		{"by its first line", "setup", "#!/usr/bin/env bash\necho hi\n", true},
		{"with Windows line endings", "setup", "#!/bin/sh\r\necho hi\r\n", true},
		{"another interpreter", "setup", "#!/usr/bin/env node\n", false},
		{"a program", "setup.exe", "MZ", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), tt.file)
			if err := os.WriteFile(path, []byte(tt.content), 0o755); err != nil {
				t.Fatal(err)
			}
			if got := isShellScript(path); got != tt.want {
				t.Errorf("isShellScript = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestSetupCommandStartsTheScriptItselfOffWindows(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("covers the other systems")
	}
	cmd, err := setupCommand("/repo/scripts/setup.sh")
	if err != nil {
		t.Fatal(err)
	}
	if len(cmd.Args) != 1 || cmd.Args[0] != "/repo/scripts/setup.sh" {
		t.Errorf("args = %q, want the script alone", cmd.Args)
	}
}
