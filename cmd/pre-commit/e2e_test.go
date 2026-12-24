//go:build !windows

package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestE2ESuitesToRun(t *testing.T) {
	portal := E2ESuite{Name: "portal", Paths: []string{"apps/portal", "packages/", "package.json", "bun.lockb"}}
	mobile := E2ESuite{Name: "mobile", Paths: []string{"apps/mobile"}, OS: []string{"darwin"}}
	suites := []E2ESuite{portal, mobile}

	tests := []struct {
		name  string
		files []string
		all   bool
		goos  string
		want  []string
	}{
		{"nothing staged", nil, false, "darwin", nil},
		{"a portal file", []string{"apps/portal/app/page.tsx"}, false, "darwin", []string{"portal"}},
		{"a shared package", []string{"packages/backend/convex/x.ts"}, false, "darwin", []string{"portal"}},
		{"both apps", []string{"apps/mobile/a.ts", "apps/portal/b.ts"}, false, "darwin", []string{"portal", "mobile"}},
		{"a darwin-only suite on linux", []string{"apps/mobile/a.ts", "apps/portal/b.ts"}, false, "linux", []string{"portal"}},
		{"a prefix of a path is not under it", []string{"apps/portal-docs/readme.md"}, false, "darwin", nil},
		{"unrelated files", []string{"README.md", "scripts/x.sh"}, false, "darwin", nil},
		{"a root file listed by name", []string{"bun.lockb"}, false, "darwin", []string{"portal"}},
		{"the root package.json", []string{"package.json"}, false, "darwin", []string{"portal"}},
		{"a nested package.json is not the root one", []string{"tools/x/package.json"}, false, "darwin", nil},
		{"--all-files runs every suite", nil, true, "darwin", []string{"portal", "mobile"}},
		{"--all-files still honours os", nil, true, "linux", []string{"portal"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []string
			for _, suite := range decideSuites(io.Discard, tt.files, suitesOn(suites, tt.goos), tt.all, "", E2EConfig{}) {
				got = append(got, suite.Name)
			}
			if strings.Join(got, ",") != strings.Join(tt.want, ",") {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestRunWithTimeoutPassesEnvAndDir(t *testing.T) {
	dir := t.TempDir()
	output, err := runWithTimeout("", dir, map[string]string{"E2E_GREETING": "hello"}, suiteLimit{tests: 10 * time.Second},
		"sh", "-c", `echo "$E2E_GREETING from $(basename "$PWD")"`)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if want := "hello from " + filepath.Base(dir); strings.TrimSpace(output) != want {
		t.Errorf("output %q, want %q", output, want)
	}
}

func TestRunWithTimeoutKillsTheWholeProcessGroup(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "child-survived")
	start := time.Now()
	// The child outlives its parent shell unless the whole group is killed.
	_, err := runWithTimeout("", "", nil, suiteLimit{tests: 500 * time.Millisecond},
		"sh", "-c", "(sleep 2; touch "+marker+") & sleep 30")

	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("expected a timeout, got %v", err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Errorf("took %s to give up", elapsed)
	}
	time.Sleep(2500 * time.Millisecond)
	if _, statErr := os.Stat(marker); statErr == nil {
		t.Error("a child process kept running after the timeout")
	}
}

// A server in a session of its own keeps the suite's output open, so before it
// was ended too the check waited for it for ever.
func TestRunWithTimeoutEndsAServerInItsOwnSession(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "server.pid")
	start := time.Now()
	_, err := runWithTimeout("", "", map[string]string{"PID_FILE": pidFile}, suiteLimit{tests: time.Second}, "sh", "-c",
		`perl -e 'use POSIX; setsid(); open F, ">", $ENV{PID_FILE}; print F "$$\n"; close F; sleep 60' & wait`)
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("expected a timeout, got %v", err)
	}
	if elapsed := time.Since(start); elapsed > 15*time.Second {
		t.Errorf("took %s to give up", elapsed)
	}
	assertGone(t, pidFile)
}

// A suite that passes may leave a helper whose own parent has ended.
func TestAFinishedSuiteLeavesNothingInItsGroup(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "helper.pid")
	_, err := runWithTimeout("", "", map[string]string{"PID_FILE": pidFile}, suiteLimit{tests: 30 * time.Second}, "sh", "-c",
		`(sleep 60 >/dev/null 2>&1 & echo $! > "$PID_FILE"); exit 0`)
	if err != nil {
		t.Fatalf("the suite passed, got %v", err)
	}
	assertGone(t, pidFile)
}

func TestWaitForE2ELockWaitsForTheHolder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "locks", "e2e.lock")
	held, _, err := waitForE2ELock(io.Discard, []string{path}, time.Now().Add(time.Second))
	if err != nil {
		t.Fatalf("first lock: %v", err)
	}

	if _, _, err := waitForE2ELock(io.Discard, []string{path}, time.Now().Add(100*time.Millisecond)); err == nil {
		t.Fatal("took a lock another run holds")
	}

	go func() {
		time.Sleep(300 * time.Millisecond)
		_ = held.Close()
	}()
	second, _, err := waitForE2ELock(io.Discard, []string{path}, time.Now().Add(10*time.Second))
	if err != nil {
		t.Fatalf("did not get the lock once it was released: %v", err)
	}
	_ = second.Close()
}

func TestE2ELockPaths(t *testing.T) {
	tests := []struct {
		name   string
		config E2EConfig
		want   []string
	}{
		{"no slots keeps the single lock", E2EConfig{LockFile: "/s/e2e.lock"}, []string{"/s/e2e.lock"}},
		{"one file per slot next to it", E2EConfig{LockFile: "/s/e2e.lock", Slots: 3},
			[]string{"/s/e2e-slot-1.lock", "/s/e2e-slot-2.lock", "/s/e2e-slot-3.lock"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := e2eLockPaths(tt.config); strings.Join(got, ",") != strings.Join(tt.want, ",") {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestWaitForE2ELockTakesTheNextFreeSlot(t *testing.T) {
	dir := t.TempDir()
	paths := e2eLockPaths(E2EConfig{LockFile: filepath.Join(dir, "e2e.lock"), Slots: 2})

	first, firstIndex, err := waitForE2ELock(io.Discard, paths, time.Now().Add(time.Second))
	if err != nil || firstIndex != 0 {
		t.Fatalf("first slot: index %d, %v", firstIndex, err)
	}
	second, secondIndex, err := waitForE2ELock(io.Discard, paths, time.Now().Add(time.Second))
	if err != nil || secondIndex != 1 {
		t.Fatalf("second slot: index %d, %v", secondIndex, err)
	}
	if _, _, err := waitForE2ELock(io.Discard, paths, time.Now().Add(100*time.Millisecond)); err == nil {
		t.Fatal("took a slot while both were held")
	}

	_ = first.Close()
	again, againIndex, err := waitForE2ELock(io.Discard, paths, time.Now().Add(time.Second))
	if err != nil || againIndex != 0 {
		t.Fatalf("freed slot: index %d, %v", againIndex, err)
	}
	_ = again.Close()
	_ = second.Close()
}

func TestRunE2ESuiteSetsTheSlot(t *testing.T) {
	suite := E2ESuite{Name: "portal", Command: "sh", Args: []string{"-c", `echo "slot=${E2E_SLOT:-none} env=$GREETING"`},
		Env: map[string]string{"GREETING": "hi"}}
	lockFile := filepath.Join(t.TempDir(), "e2e.lock")

	tests := []struct {
		name  string
		slots int
		want  string
	}{
		{"single lock sets no slot", 0, "slot=none env=hi"},
		{"slots hand out the first free one", 2, "slot=1 env=hi"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			output, err := runE2ESuite(io.Discard, suite, E2EConfig{LockFile: lockFile, Slots: tt.slots, LockWaitSeconds: 1}, e2eRun{})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if strings.TrimSpace(output) != tt.want {
				t.Errorf("output %q, want %q", output, tt.want)
			}
		})
	}
	if _, ok := suite.Env[E2ESlotEnv]; ok {
		t.Error("E2E_SLOT leaked into the suite's configured env")
	}
}

func TestCheckE2EReportsEachSuite(t *testing.T) {
	reportDir = t.TempDir()
	t.Cleanup(func() { reportDir = "" })
	config := E2EConfig{
		LockFile: filepath.Join(t.TempDir(), "e2e.lock"),
		Suites: []E2ESuite{
			{Name: "Portal", Paths: []string{"apps/portal"}, Command: "sh", Args: []string{"-c", "echo all 38 passed"}},
			{Name: "Mobile App", Paths: []string{"apps/mobile"}, Command: "sh", Args: []string{"-c", "echo Error: sign-in failed; exit 1"}},
			{Name: "Docs", Paths: []string{"docs"}, Command: "false"},
		},
	}

	err := checkE2E(&bytes.Buffer{}, []string{"apps/portal/a.ts", "apps/mobile/b.ts"}, false, config)

	if err == nil || !strings.Contains(err.Error(), "Mobile App") || strings.Contains(err.Error(), "Portal") {
		t.Fatalf("expected only the mobile suite to fail, got %v", err)
	}
	full, readErr := os.ReadFile(filepath.Join(reportDir, "e2e", "portal", "fullreport.txt"))
	if readErr != nil || !strings.Contains(string(full), "all 38 passed") {
		t.Errorf("portal report: %q, %v", full, readErr)
	}
	findings, readErr := os.ReadFile(filepath.Join(reportDir, "e2e", "mobile-app", "findings.txt"))
	if readErr != nil || !strings.Contains(string(findings), "sign-in failed") {
		t.Errorf("mobile findings: %q, %v", findings, readErr)
	}
	if _, statErr := os.Stat(filepath.Join(reportDir, "e2e", "docs")); statErr == nil {
		t.Error("ran a suite whose paths did not change")
	}
}

func TestCheckE2EWithNothingAffected(t *testing.T) {
	config := E2EConfig{Suites: []E2ESuite{{Name: "portal", Paths: []string{"apps/portal"}, Command: "false"}}}
	if err := checkE2E(&bytes.Buffer{}, []string{"README.md"}, false, config); err != nil {
		t.Errorf("expected no run, got %v", err)
	}
}

func TestCheckE2EPrintsAStepPerSuite(t *testing.T) {
	reportDir = t.TempDir()
	t.Cleanup(func() { reportDir = "" })
	config := E2EConfig{
		LockFile: filepath.Join(t.TempDir(), "e2e.lock"),
		Suites: []E2ESuite{
			{Name: "web", Paths: []string{"apps/web"}, Command: "true"},
			{Name: "android", Paths: []string{"apps/mobile"}, Command: "false"},
		},
	}
	var out bytes.Buffer

	_ = checkE2E(&out, []string{"apps/web/a.ts", "apps/mobile/b.ts"}, false, config)

	for _, pattern := range []string{
		`(?m)^  ▶ \d{2}:\d{2}:\d{2} End-to-end tests web$`,
		`(?m)^  ✅ End-to-end tests web \(\d{2}:\d{2}:\d{2}, \S+\)$`,
		`(?m)^  ▶ \d{2}:\d{2}:\d{2} End-to-end tests android$`,
		`(?m)^  ❌ End-to-end tests android \(\d{2}:\d{2}:\d{2}, \S+\)$`,
	} {
		if !regexp.MustCompile(pattern).MatchString(out.String()) {
			t.Errorf("output does not match %s:\n%s", pattern, out.String())
		}
	}
}

func TestOnlyNamedSuites(t *testing.T) {
	suites := []E2ESuite{{Name: "portal"}, {Name: "mobile"}, {Name: "mobile-android"}}
	tests := []struct {
		name    string
		flag    string
		want    string
		wantErr bool
	}{
		{"no flag runs every suite", "", "portal,mobile,mobile-android", false},
		{"one suite", "mobile", "mobile", false},
		{"several, in config order", "mobile-android, portal", "portal,mobile-android", false},
		{"an unknown name is an error", "mobile,ios", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := withNamedSuites(E2EConfig{Suites: suites}, tt.flag)
			got, err := onlyNamedSuites(config.Suites, config.Only)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			var names []string
			for _, s := range got {
				names = append(names, s.Name)
			}
			if strings.Join(names, ",") != tt.want {
				t.Errorf("got %v, want %s", names, tt.want)
			}
		})
	}
}
