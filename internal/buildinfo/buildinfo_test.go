package buildinfo

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"testing"
)

// buildProgram compiles a throwaway program the way the justfile does. It is
// only ever read, never run.
func buildProgram(t *testing.T, version string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range map[string]string{
		"go.mod":  "module example.com/program\n\ngo 1.23\n",
		"main.go": "package main\n\nfunc main() {}\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(dir, "program")
	cmd := exec.Command("go", "build", "-ldflags", "-X github.com/milehighideas/claude-hooks/internal/buildinfo.version="+version+" -s -w", "-o", path, ".")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	return path
}

func TestFileVersionReadsTheLinkedVersion(t *testing.T) {
	got, err := FileVersion(buildProgram(t, "v0.20261222.4"))
	if err != nil || got != "v0.20261222.4" {
		t.Errorf("FileVersion = %q, %v, want v0.20261222.4", got, err)
	}
	notABinary := filepath.Join(t.TempDir(), "half-copied")
	if err := os.WriteFile(notABinary, []byte("half"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got, err := FileVersion(notABinary); err == nil {
		t.Errorf("FileVersion of a half-copied file = %q, want an error", got)
	}
}

func TestResolve(t *testing.T) {
	checkout := func(modified string) *debug.BuildInfo {
		return &debug.BuildInfo{
			Main: debug.Module{Version: "v0.20261222.4-0.20261222161358-0e66a63b62e6"},
			Settings: []debug.BuildSetting{
				{Key: "vcs.revision", Value: "0e66a63b62e6c8351d88eb3f9cfff05d898665e2"},
				{Key: "vcs.modified", Value: modified},
			},
		}
	}
	tests := []struct {
		name   string
		linked string
		info   *debug.BuildInfo
		want   string
	}{
		{"release build", "v0.20261222.3", checkout("true"), "v0.20261222.3"},
		{"local build past a release", "v0.20261222.3-2-g0e66a63-dirty", checkout("true"), "v0.20261222.3-2-g0e66a63-dirty"},
		{"local build without tags", "0e66a63", checkout("false"), "dev-0e66a63"},
		{"go build in a checkout", "", checkout("false"), "dev-0e66a63b"},
		{"go build with uncommitted changes", "", checkout("true"), "dev-0e66a63b-dirty"},
		{"go install at a version", "", &debug.BuildInfo{Main: debug.Module{Version: "v0.20261222.3"}}, "v0.20261222.3"},
		{"no information", "", &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}}, "dev"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := resolve(tt.linked, tt.info); got != tt.want {
				t.Errorf("resolve(%q) = %q, want %q", tt.linked, got, tt.want)
			}
		})
	}
}
