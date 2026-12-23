//go:build !windows

package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/milehighideas/claude-hooks/internal/checknames"
	"github.com/milehighideas/claude-hooks/internal/queuedash"
)

// failingTool is every tool the checks below start. It says what a real one says
// when it is terminated, waits to be ended, and then exits as a failure.
const failingTool = `#!/bin/sh
trap 'echo "error: script was terminated by signal SIGTERM"; exit 1' TERM
echo "src/a.ts(1,1): error TS2322: bad"
echo $$ > "$TOOL_PID.new" && mv "$TOOL_PID.new" "$TOOL_PID"
sleep 300 &
wait
`

// skippedCheck is one check as run starts it, and the steps it can be skipped by.
type skippedCheck struct {
	name, key string
	// part is a step inside the check, for one made of steps.
	part string
	fn   func(w io.Writer) error
}

// skippedChecks are all the checks that start a command, in a repository where
// each command is failingTool.
func skippedChecks(t *testing.T) []skippedCheck {
	t.Helper()
	repo := t.TempDir()
	bin := filepath.Join(repo, "node_modules", ".bin")
	for _, tool := range []string{"oxlint", "eslint", "tsc", "tsc-files", "pnpm", "bun", "go", "golangci-lint", "validate-frontend-structure"} {
		writeTool(t, filepath.Join(bin, tool))
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("TOOL_PID", filepath.Join(repo, "tool.pid"))
	previous, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(repo); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(previous) })
	if err := os.WriteFile(".convex-lint.json", []byte(`{"errorRules": ["convex/x"], "appPaths": ["convex"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	apps := map[string]AppConfig{"web": {Path: repo, Filter: "web"}}
	files := map[string][]string{"web": {filepath.Join(repo, "a.ts")}}
	return []skippedCheck{
		{"Bundle check", "bundleCheck", "", func(io.Writer) error {
			return runBundleCheck(BundleCheckConfig{Apps: []string{"web"}}, apps, "bun")
		}},
		{"Build check", "buildCheck", "", func(io.Writer) error { return checkBuild(BuildConfig{Apps: []string{"web"}}, apps) }},
		{"Native build", "nativeBuild", "", func(io.Writer) error {
			return checkNativeBuild([]string{"ios/A.swift"}, NativeBuildConfig{Apps: []NativeBuildApp{{Name: "iOS", Path: "ios", Dir: repo, Command: filepath.Join(bin, "pnpm")}}})
		}},
		{"Go linting", "goLint", "", func(io.Writer) error {
			if err := os.MkdirAll("cmd", 0o755); err != nil {
				return err
			}
			return checkGoLint([]string{"cmd/a.go"}, GoLintConfig{Paths: []string{"cmd"}})
		}},
		{"Go tests", "goTests", "", func(io.Writer) error { return runGoTests(GoTestsConfig{}, repo, []string{"a.go"}) }},
		{"Frontend structure", "frontendStructure", "", func(io.Writer) error { return runFrontendStructureCheck(apps, nil) }},
		{"Convex check", "convexCheck", "", func(io.Writer) error {
			return runConvexCheck(repo, []string{filepath.Join(repo, "convex", "a.ts")})
		}},
		{"Lint", "lint", "Lint web", func(w io.Writer) error {
			return runLintTo(w, apps, nil, true, LintFilter{Linter: "oxlint"}, true, "bun")
		}},
		{"Typecheck", "typecheck", "Typecheck web", func(w io.Writer) error {
			return runTypecheckTo(w, apps, nil, true, TypecheckFilter{}, true, "bun")
		}},
		{"Typecheck", "typecheck", "Typecheck web", func(w io.Writer) error {
			return runTypecheckTo(w, apps, files, false, TypecheckFilter{}, false, "bun")
		}},
		{"Tests", "tests", "Tests web", func(io.Writer) error {
			ctx := testRunContext(false)
			ctx.AllApps, ctx.PackageManager = apps, "bun"
			ctx.Config.Retries = 3
			return runTests(ctx)
		}},
		{"Oracles", "oracles", "Oracles app", func(w io.Writer) error {
			suite := OracleSuite{Name: "app", Paths: []string{"a.ts"}, Command: filepath.Join(bin, "bun")}
			return runOracles(w, []string{"a.ts"}, false, OraclesConfig{Suites: []OracleSuite{suite}}, nil)
		}},
		{"End-to-end tests", "e2e", "End-to-end tests app", func(w io.Writer) error {
			suite := E2ESuite{Name: "app", Paths: []string{"a.ts"}, Command: filepath.Join(bin, "bun")}
			return checkE2E(w, []string{"a.ts"}, true, E2EConfig{Suites: []E2ESuite{suite}, LockFile: filepath.Join(repo, "e2e.lock")})
		}},
	}
}

func writeTool(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(failingTool), 0o755); err != nil {
		t.Fatal(err)
	}
}

// captureStdout sends os.Stdout to a file for the rest of the test, and returns
// a func that reads it.
func captureStdout(t *testing.T) func() string {
	t.Helper()
	original := os.Stdout
	captured, err := os.Create(filepath.Join(t.TempDir(), "stdout"))
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = captured
	t.Cleanup(func() { os.Stdout = original; _ = captured.Close() })
	return func() string {
		data, err := os.ReadFile(captured.Name())
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
}

func findingsUnder(t *testing.T, dir string) []string {
	t.Helper()
	var found []string
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err == nil && entry.Name() == "findings.txt" {
			data, _ := os.ReadFile(path)
			found = append(found, path+":\n"+string(data))
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// Whichever check it is and however the skip was asked, a check that a skip ended
// is a skipped one: its terminated command is no finding and no failure.
func TestACheckEndedByASkipNeverFails(t *testing.T) {
	for index, check := range skippedChecks(t) {
		asks := map[string]string{"skip all": "", "skip " + check.name: check.name}
		if check.part != "" {
			asks["skip "+check.part] = check.part
		}
		for ask, step := range asks {
			t.Run(fmt.Sprintf("%d %s, %s", index, check.name, ask), func(t *testing.T) {
				control, write := useSteps(t)
				useReportDir(t)
				watchSteps(t)
				stdout := captureStdout(t)
				pidFile := os.Getenv("TOOL_PID")
				_ = os.Remove(pidFile)
				finished := make(chan struct{})
				var out bytes.Buffer
				done := inBackground(t, pidFile, func() error {
					return runCheck(&out, check.name, check.key, func() error {
						defer close(finished)
						return check.fn(os.Stdout)
					})
				})
				tool := readPID(t, pidFile)
				t.Cleanup(func() { _ = syscall.Kill(-tool, syscall.SIGKILL) })

				if step == "" {
					askSkipAll(t, control)
				} else {
					write(step)
				}
				mustEnd(t, done)
				control.ending.Wait()
				// What the check does after it was left behind counts too.
				select {
				case <-finished:
				case <-time.After(10 * time.Second):
					t.Fatal("the check never returned")
				}

				if found := findingsUnder(t, reportDir); len(found) != 0 {
					t.Errorf("findings were reported:\n%s", strings.Join(found, "\n"))
				}
				log := stdout() + out.String()
				if strings.Contains(log, "❌") || !strings.Contains(log, "skipped on request") {
					t.Errorf("not shown as skipped:\n%s", log)
				}
				for _, parsed := range queuedash.ParseLog(log).Steps {
					if parsed.Result == queuedash.StepFailed || parsed.Result == queuedash.StepWarning {
						t.Errorf("%s reads as %s on the dashboard:\n%s", parsed.Name, parsed.Result, log)
					}
				}
				if syscall.Kill(tool, 0) == nil {
					t.Error("the check's command is still running")
				}
			})
		}
	}
}

// A skip that comes just before a check starts its command ends it as well.
func TestASkipBeforeTheCommandStartsIsNoFailure(t *testing.T) {
	control, _ := useSteps(t)
	useReportDir(t)
	var out bytes.Buffer
	err := runCheck(&out, "Go tests", "goTests", func() error {
		askSkipAll(t, control)
		output, err := runCheckCommand("Go tests", ".", "touch", filepath.Join(reportDir, "started"))
		if err == nil {
			t.Error("the command started")
		}
		_ = writeRunReport("go-tests", "Go tests", output, err != nil)
		printStatusTo(&out, "Go tests", false, "1 target(s) failed")
		return errors.New("go test failed")
	})
	if err != nil {
		t.Errorf("err = %v, want none", err)
	}
	if strings.Contains(out.String(), "❌") || !strings.Contains(out.String(), ", skipped)") {
		t.Errorf("not shown as skipped:\n%s", out.String())
	}
	if found := findingsUnder(t, reportDir); len(found) != 0 {
		t.Errorf("findings were reported: %v", found)
	}
}

// No check that a skip abandons may report anything after it, also one that
// works in this process: each needs its report folder on the list.
func TestAnAbandonedCheckReportsNothing(t *testing.T) {
	folders := map[string][]string{}
	for folder, step := range reportFolders {
		folders[step] = append(folders[step], folder)
	}
	withoutReport := map[string]bool{"Maestro validation": true}
	beforeTheChecks := map[string]bool{"changelog": true, "lintStaged": true, "tiersGen": true, "linguiExtract": true}
	for _, check := range checknames.All {
		if checknames.WritesFiles[check.Key] || hasOwnSteps[check.Key] || beforeTheChecks[check.Key] || withoutReport[check.Name] {
			continue
		}
		if len(folders[check.Name]) == 0 {
			t.Errorf("%s has no report folder in reportFolders", check.Name)
			continue
		}
		control, _ := useSteps(t)
		useReportDir(t)
		control.setEndable(check.Name)
		control.endStep(check.Name)
		for _, folder := range folders[check.Name] {
			_ = writeRunReport(folder, check.Name, "error: terminated", true)
			_ = writeAppRunReport(folder, "web", check.Name, "error: terminated", true)
		}
		if found := findingsUnder(t, reportDir); len(found) != 0 {
			t.Errorf("%s still reported: %v", check.Name, found)
		}
	}
}

// Every folder a check reports to is known, so a new one cannot be forgotten.
func TestReportFoldersAreTheOnesInUse(t *testing.T) {
	sources, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var code strings.Builder
	for _, source := range sources {
		if strings.HasSuffix(source, "_test.go") || source == "end_step.go" {
			continue
		}
		data, err := os.ReadFile(source)
		if err != nil {
			t.Fatal(err)
		}
		code.Write(data)
	}
	names := map[string]bool{}
	for _, check := range checknames.All {
		names[check.Name] = true
	}
	for folder, step := range reportFolders {
		if !strings.Contains(code.String(), `"`+folder+`"`) {
			t.Errorf("nothing reports to %q", folder)
		}
		if !names[step] {
			t.Errorf("no check is named %q", step)
		}
	}
}

// A failure from before the skip stays to be seen, and does not block.
func TestAFailureBeforeTheSkipStaysVisible(t *testing.T) {
	control, write := useSteps(t)
	useReportDir(t)
	var out bytes.Buffer
	err := runCheck(&out, "Go tests", "goTests", func() error {
		_ = writeRunReport("go-tests", "Go tests", "error: real", true)
		printStatusTo(&out, "Go tests", false, "1 target(s) failed")
		write("Go tests")
		return errors.New("go test failed")
	})
	if err != nil {
		t.Errorf("err = %v, want none once it was asked to be skipped", err)
	}
	if !strings.Contains(out.String(), "❌ Go tests (") || !strings.Contains(out.String(), "does not block") {
		t.Errorf("the failure is gone:\n%s", out.String())
	}
	if len(findingsUnder(t, reportDir)) != 1 {
		t.Error("its findings are gone")
	}
	if control.isAbandoned("Go tests") {
		t.Error("a check that had finished was abandoned")
	}
}
