package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// appWithCompiler is an app whose installed tsgo is the given shell script.
func appWithCompiler(t *testing.T, script string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in compiler is a shell script")
	}
	app := t.TempDir()
	bin := filepath.Join(app, "node_modules", ".bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "tsgo"), []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	return app
}

func TestTypecheckPassesOnlyWhenTheCompilerFinished(t *testing.T) {
	const filtered = `echo "src/a.ts(1,1): error TS2589: Too deep."; `
	tests := []struct {
		name, script, wantErr string
	}{
		{"clean", "exit 0", ""},
		{"only filtered errors", filtered + "exit 2", ""},
		{"a real error", `echo "src/a.ts(1,1): error TS2322: No."; exit 2`, "found 1 typecheck error(s)"},
		{"killed", "kill -9 $$", "did not finish"},
		{"killed after filtered errors", filtered + "kill -9 $$", "did not finish"},
		{"its launcher reports the kill", "exit 137", "did not finish"},
		{"failed without naming a file", `echo "error TS5083: Cannot read file 'tsconfig.json'."; exit 1`, "did not finish"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tsgo := true
			_, err := runFilteredTypecheckBuffered("web", appWithCompiler(t, tt.script), "web", "bun", TypecheckFilter{UseTsgo: &tsgo}, 0)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("want a pass, got %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("want an error with %q, got %v", tt.wantErr, err)
			}
		})
	}
}
