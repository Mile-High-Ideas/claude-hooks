//go:build !windows

package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// expiry runs limit until it is up, or for a while when it is not.
func expiry(t *testing.T, limit suiteLimit) *errSuiteTimeout {
	t.Helper()
	finished := make(chan struct{})
	defer close(finished)
	select {
	case timeout := <-limit.expired(finished):
		return timeout
	case <-time.After(3 * time.Second):
		t.Fatal("no limit was reached")
		return nil
	}
}

func TestTheBuildHasItsOwnLimit(t *testing.T) {
	useSteps(t)
	built := filepath.Join(t.TempDir(), "done")

	// Not built in time.
	if got := expiry(t, suiteLimit{tests: time.Hour, build: 100 * time.Millisecond, built: built}); !got.building || got.setting != "buildTimeoutSeconds" {
		t.Errorf("a slow build: %+v, want the build's limit", got)
	}

	// A build longer than the tests' limit leaves the tests all of theirs.
	begun := time.Now()
	time.AfterFunc(400*time.Millisecond, func() { writeFile(t, built, "") })
	got := expiry(t, suiteLimit{tests: 300 * time.Millisecond, build: 2 * time.Second, built: built})
	if took := time.Since(begun); got.building || got.setting != "timeoutSeconds" || took < 700*time.Millisecond {
		t.Errorf("after %v: %+v, want the tests' limit once the build and their time are up", took, got)
	}

	// Without a build limit, the one there is covers everything.
	if got := expiry(t, suiteLimit{tests: 100 * time.Millisecond}); got.building || got.setting != "timeoutSeconds" {
		t.Errorf("without a build limit: %+v", got)
	}
}

// A suite as it is configured: it tells when it is built, and what it got done
// is said when it runs out of time.
func TestCheckE2EWithABuildLimit(t *testing.T) {
	newE2ERepo(t)("apps/mobile/a.ts", "a")
	useSteps(t)
	useReportDir(t)
	dir := t.TempDir()
	suite := func(script string) E2EConfig {
		s := shellSuite(dir, "mobile", script)
		s.TimeoutSeconds, s.BuildTimeoutSeconds = 2, 10
		return E2EConfig{LockFile: filepath.Join(dir, "e2e.lock"), Suites: []E2ESuite{s}}
	}
	var out bytes.Buffer
	if err := checkE2E(&out, []string{"apps/mobile/a.ts"}, false, suite(`sleep 3; touch "$E2E_BUILD_DONE"; sleep 0.5`)); err != nil {
		t.Errorf("a build longer than the tests' limit: %v", err)
	}
	out.Reset()
	err := checkE2E(&out, []string{"apps/mobile/a.ts"}, false, suite(`touch "$E2E_BUILD_DONE"; echo "[Passed] Sign in (1s)"; sleep 60`))
	const want = "timed out after 2s (limit timeoutSeconds): 1 test passed, none failed"
	if err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(out.String(), want) {
		t.Errorf("err = %v, want %q there and in:\n%s", err, want, out.String())
	}
}
