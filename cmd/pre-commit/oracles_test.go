//go:build !windows

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func useReportDir(t *testing.T) {
	t.Helper()
	reportDir = t.TempDir()
	t.Cleanup(func() { reportDir = "" })
}

func oracleShellSuite(name, path, script string) OracleSuite {
	return OracleSuite{Name: name, Paths: []string{path}, Command: "sh", Args: []string{"-c", script}}
}

func TestOracleSuitesToRun(t *testing.T) {
	suites := []OracleSuite{
		{Name: "backend", Paths: []string{"packages/backend/", "bun.lockb"}},
		{Name: "pricing", Paths: []string{"packages/pricing"}},
	}
	tests := []struct {
		name  string
		files []string
		all   bool
		want  string
	}{
		{"nothing staged", nil, false, ""},
		{"a file under a suite's path", []string{"packages/backend/convex/x.ts"}, false, "backend"},
		{"a root file listed by name", []string{"bun.lockb"}, false, "backend"},
		{"both suites", []string{"packages/pricing/a.ts", "packages/backend/b.ts"}, false, "backend,pricing"},
		{"a prefix of a path is not under it", []string{"packages/pricing-docs/a.md"}, false, ""},
		{"unrelated files", []string{"apps/web/page.tsx"}, false, ""},
		{"--all-files runs every suite", nil, true, "backend,pricing"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []string
			for _, suite := range oracleSuitesToRun(tt.files, suites, tt.all) {
				got = append(got, suite.Name)
			}
			if strings.Join(got, ",") != tt.want {
				t.Errorf("got %v, want %s", got, tt.want)
			}
		})
	}
}

func TestRunOraclesPrintsItsOwnLines(t *testing.T) {
	const stamp = `\d{2}:\d{2}:\d{2}`
	passing := oracleShellSuite("backend", "packages/backend", "echo 201 passed")
	failing := oracleShellSuite("pricing", "packages/pricing", "echo 'Tests  2 failed | 5 passed'; exit 1")
	tests := []struct {
		name    string
		files   []string
		wantErr string
		want    []string
		absent  []string
	}{
		{
			name:  "passing",
			files: []string{"packages/backend/a.ts"},
			want: []string{
				`(?m)^  ▶ ` + stamp + ` Oracles backend$`,
				`(?m)^  ✅ Oracles backend \(` + stamp + `, \S+\)$`,
				`(?m)^  ✅ Oracles \(` + stamp + `, \S+\)$`,
			},
			absent: []string{"pricing", "skipped"},
		},
		{
			name:    "one suite failing does not stop the other",
			files:   []string{"packages/pricing/a.ts", "packages/backend/a.ts"},
			wantErr: "pricing: exit status 1",
			want: []string{
				`(?m)^  ✅ Oracles backend \(` + stamp + `, \S+\)$`,
				`(?m)^  ❌ Oracles pricing \(` + stamp + `, \S+, 2 failed\)$`,
				`(?m)^     → .*/oracles/$`,
				`(?m)^  ❌ Oracles \(` + stamp + `, \S+\)$`,
			},
		},
		{
			name:   "unaffected",
			files:  []string{"apps/web/page.tsx"},
			want:   []string{`(?m)^  ✅ Oracles \(` + stamp + `, \S+, skipped\)$`},
			absent: []string{"Oracles backend", "Oracles pricing"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			useReportDir(t)
			var out bytes.Buffer
			// run() starts the check's own step before calling it.
			beginStep(&out, oraclesStep)

			err := runOracles(&out, tt.files, false, OraclesConfig{Suites: []OracleSuite{passing, failing}}, nil)

			if tt.wantErr == "" && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Fatalf("err = %v, want it to contain %q", err, tt.wantErr)
			}
			for _, pattern := range tt.want {
				if !regexp.MustCompile(pattern).MatchString(out.String()) {
					t.Errorf("output does not match %s:\n%s", pattern, out.String())
				}
			}
			for _, text := range tt.absent {
				if strings.Contains(out.String(), text) {
					t.Errorf("output should not contain %q:\n%s", text, out.String())
				}
			}
		})
	}
}

func TestCheckOraclesWritesAReportPerSuite(t *testing.T) {
	useReportDir(t)
	config := OraclesConfig{Suites: []OracleSuite{
		oracleShellSuite("backend", "a", "echo 201 passed"),
		oracleShellSuite("Price Rules", "a", "echo Error: law broken; exit 1"),
	}}

	if err := checkOracles(&bytes.Buffer{}, []string{"a/x.ts"}, false, config, nil); err == nil {
		t.Fatal("a failing suite did not fail the check")
	}

	passed, err := os.ReadFile(filepath.Join(reportDir, "oracles", "backend", "fullreport.txt"))
	if err != nil || !strings.Contains(string(passed), "201 passed") {
		t.Errorf("backend report: %q, %v", passed, err)
	}
	if _, err := os.Stat(filepath.Join(reportDir, "oracles", "backend", "findings.txt")); err == nil {
		t.Error("a passing suite wrote findings")
	}
	findings, err := os.ReadFile(filepath.Join(reportDir, "oracles", "price-rules", "findings.txt"))
	if err != nil || !strings.Contains(string(findings), "law broken") {
		t.Errorf("price-rules findings: %q, %v", findings, err)
	}
}

func TestOracleSuiteEnvDirAndTimeout(t *testing.T) {
	useReportDir(t)
	dir := t.TempDir()
	suite := oracleShellSuite("backend", "a", `echo "seed=$ORACLE_SEED global=$GLOBAL in $(basename "$PWD")"`)
	suite.Dir = dir
	suite.Env = map[string]string{"ORACLE_SEED": "7"}

	if err := runOracleSuite(&bytes.Buffer{}, suite, map[string]string{"GLOBAL": "g", "ORACLE_SEED": "1"}); err != nil {
		t.Fatal(err)
	}
	report, _ := os.ReadFile(filepath.Join(reportDir, "oracles", "backend", "fullreport.txt"))
	if want := "seed=7 global=g in " + filepath.Base(dir); !strings.Contains(string(report), want) {
		t.Errorf("report %q lacks %q", report, want)
	}

	slow := oracleShellSuite("slow", "a", "sleep 30")
	slow.TimeoutSeconds = 1
	start := time.Now()
	err := runOracleSuite(&bytes.Buffer{}, slow, nil)
	if err == nil || !strings.Contains(err.Error(), "timed out after 1s") {
		t.Errorf("err = %v, want a timeout", err)
	}
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Errorf("took %s to give up", elapsed)
	}

	missing := OracleSuite{Name: "missing", Paths: []string{"a"}, Command: "no-such-oracle-runner"}
	if err := runOracleSuite(&bytes.Buffer{}, missing, nil); err == nil {
		t.Error("a suite whose command does not exist passed")
	}
}

// Oracles have no skip of their own: they take the one every step takes.
func TestOraclesTakeTheQueuesSkip(t *testing.T) {
	config := OraclesConfig{Suites: []OracleSuite{oracleShellSuite("backend", "a", "exit 1")}}

	t.Run("before the start", func(t *testing.T) {
		useReportDir(t)
		useSteps(t, "Oracles")
		var out bytes.Buffer
		if err := checkOracles(&out, []string{"a/x.ts"}, false, config, nil); err != nil {
			t.Fatalf("a skip is not a failure: %v", err)
		}
		if !strings.Contains(out.String(), "⏩ Oracles backend skipped on request") {
			t.Errorf("output does not name the skip:\n%s", out.String())
		}
	})

	t.Run("mid-run", func(t *testing.T) {
		useReportDir(t)
		_, writeControl := useSteps(t)
		watchSteps(t)
		started := filepath.Join(t.TempDir(), "started")
		slow := OraclesConfig{Suites: []OracleSuite{oracleShellSuite("backend", "a", "echo up > "+started+"; sleep 60")}}
		type outcome struct {
			output string
			err    error
		}
		result := make(chan outcome, 1)
		go func() {
			var out bytes.Buffer
			err := checkOracles(&out, []string{"a/x.ts"}, false, slow, nil)
			result <- outcome{out.String(), err}
		}()
		waitForFile(t, started)
		writeControl("Oracles")
		select {
		case got := <-result:
			if got.err != nil || !strings.Contains(got.output, "⏩ Oracles backend skipped on request") || strings.Contains(got.output, "❌") {
				t.Errorf("err %v, output:\n%s", got.err, got.output)
			}
		case <-time.After(20 * time.Second):
			t.Fatal("the suite kept running after the skip")
		}
	})
}

func TestLoadConfigOracles(t *testing.T) {
	const suite = `{"name": "backend", "paths": ["packages/backend/"], "dir": "packages/backend", "command": "bun", "args": ["run", "test:oracles"], "timeoutSeconds": 300}`
	tests := []struct {
		name    string
		config  string
		wantErr string
		wantOn  bool
	}{
		{"no oracle config leaves the check off", `{"features": {"tests": true}}`, "", false},
		{"suites without the feature stay off", `{"oraclesConfig": {"suites": [{}]}}`, "", false},
		{"on with a suite", `{"features": {"oracles": true}, "oraclesConfig": {"suites": [` + suite + `]}}`, "", true},
		{"on with no suites", `{"features": {"oracles": true}}`, "no suite is listed", false},
		{"a suite without a name", `{"features": {"oracles": true}, "oraclesConfig": {"suites": [{"paths": ["a"], "command": "x"}]}}`, "name is required", false},
		{"a suite without paths", `{"features": {"oracles": true}, "oraclesConfig": {"suites": [{"name": "a", "command": "x"}]}}`, "a has no paths", false},
		{"a suite without a command", `{"features": {"oracles": true}, "oraclesConfig": {"suites": [{"name": "a", "paths": ["a"]}]}}`, "a has no command", false},
		{"two suites with one name", `{"features": {"oracles": true}, "oraclesConfig": {"suites": [` + suite + `,` + suite + `]}}`, "backend is listed twice", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			newE2ERepo(t)(".pre-commit.json", tt.config)
			config, err := loadConfig()
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want it to contain %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if config.Features.Oracles != tt.wantOn {
				t.Errorf("oracles = %v, want %v", config.Features.Oracles, tt.wantOn)
			}
		})
	}
}

// The whole run in a repo with no oracle config prints nothing about oracles.
func TestRunWithoutOracleConfigNamesNoOracles(t *testing.T) {
	stage := newE2ERepo(t)
	stage(".pre-commit.json", `{"features": {"consoleCheck": true}, "reportDir": "reports"}`)
	stage("packages/backend/a.ts", "export const a = 1;")
	t.Cleanup(func() { reportDir = "" })

	original := os.Stdout
	captured, err := os.Create(filepath.Join(t.TempDir(), "stdout"))
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = captured
	runErr := run()
	os.Stdout = original
	if runErr != nil {
		t.Errorf("run: %v", runErr)
	}
	data, err := os.ReadFile(captured.Name())
	if err != nil {
		t.Fatal(err)
	}
	output := string(data)

	if !strings.Contains(output, "ALL PRE-COMMIT CHECKS PASSED") {
		t.Fatalf("the run did not finish:\n%s", output)
	}
	if strings.Contains(strings.ToLower(output), "oracle") {
		t.Errorf("a repo with no oracle config got an oracles line:\n%s", output)
	}
}

// A check that returns without a status line still ends its step.
func TestFinishStepEndsASilentStep(t *testing.T) {
	useReportDir(t)
	var out bytes.Buffer
	beginStep(&out, "Convex check")
	finishStep(&out, "Convex check", nil)
	if strings.Count(out.String(), "✅ Convex check (") != 1 {
		t.Errorf("a silent step did not end:\n%s", out.String())
	}

	out.Reset()
	beginStep(&out, "Lint")
	printStatusTo(&out, "Lint", false, "3 errors")
	finishStep(&out, "Lint", os.ErrInvalid)
	if strings.Count(out.String(), " Lint (") != 1 {
		t.Errorf("a step that ended itself ended twice:\n%s", out.String())
	}
}
