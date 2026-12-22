package main

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// testsRunningEnv is set in everything this test binary starts.
const testsRunningEnv = "COMMIT_QUEUE_TESTS_RUNNING"

// TestMain ends a test binary that was started by a test binary. Code under
// test that starts "this program" would start the tests again, each of which
// does the same, without end: thousands of processes in minutes. The tests
// never do that (see builtBinary); this is for the day one does by mistake.
func TestMain(m *testing.M) {
	if os.Getenv(testsRunningEnv) != "" {
		fmt.Fprintf(os.Stderr, "the tests started themselves with %q\n", os.Args[1:])
		os.Exit(97)
	}
	if err := os.Setenv(testsRunningEnv, "1"); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	code := m.Run()
	if binariesDir != "" {
		_ = os.RemoveAll(binariesDir)
	}
	os.Exit(code)
}

var binariesDir string

var buildBinaries = sync.OnceValue(func() error {
	dir, err := os.MkdirTemp("", "commit-queue-under-test")
	if err != nil {
		return err
	}
	binariesDir = dir
	out, err := exec.Command("go", "build", "-buildvcs=false", "-o", dir+string(filepath.Separator), ".", "../pre-commit").CombinedOutput()
	if err != nil {
		return fmt.Errorf("build the binaries under test: %w\n%s", err, out)
	}
	return nil
})

// builtBinary is the real commit-queue or pre-commit, built once from this
// source, for tests that need one as a process of its own. It is never this
// test binary.
func builtBinary(t *testing.T, name string) string {
	t.Helper()
	if err := buildBinaries(); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(binariesDir, name)
}

// A program that starts its own executable starts the tests again when it runs
// under one. These files look their own path up for another reason.
func TestNothingStartsItsOwnExecutable(t *testing.T) {
	allowed := map[string]string{
		"cmd/auto-convex-gen/main.go":           "finds convex-gen beside it",
		"cmd/pre-commit/frontend_structure.go":  "finds validate-frontend-structure beside it",
		"cmd/commit-queue/installed_version.go": "reads the file's build information",
		"internal/commitqueue/stop_unix.go":     "compares its name with a process's",
	}
	root := filepath.Join("..", "..")
	for _, dir := range []string{"cmd", "internal", "scripts"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") {
				return err
			}
			name, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			name = filepath.ToSlash(name)
			if allowed[name] != "" || name == "cmd/commit-queue/binaries_test.go" {
				return nil
			}
			source, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			for _, own := range []string{"os.Executable(", "os.Args[0]", "/proc/self/exe"} {
				if strings.Contains(string(source), own) {
					t.Errorf("%s uses %s: say why in this test, or use builtBinary", name, own)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
