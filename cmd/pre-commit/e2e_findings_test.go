package main

import (
	"strings"
	"testing"
)

const buildNoise = `warning: Run script build phase 'Upload Debug Symbols' will be run during every build
libtool: warning: 'States.o' has no symbols
    clang -x objective-c++ -Werror=return-type -Wno-missing-field a.mm
❌ Google Maps libraries NOT detected. HAVE_GOOGLE_MAPS set to 0.
w: DevMenu.kt:12:3 'getter for errors' is deprecated
`

const playwrightReport = `[1/3] [chromium] › e2e/access.spec.ts:16:3 › is told plainly that they cannot create a customer
[WebServer] ⨯ The requested resource isn't a valid image
  1) [chromium] › e2e/job.spec.ts:7:1 › saves the folder › its dialog names the job ─────────

    TimeoutError: locator.click: Timeout 10000ms exceeded.

  2) [chromium] › e2e/menu.spec.ts:9:1 › opens the menu ─────────────

    Error: expect(locator).toBeVisible() failed

  1 failed
    [chromium] › e2e/job.spec.ts:7:1 › saves the folder ────
  1 flaky
    [chromium] › e2e/menu.spec.ts:9:1 › opens the menu ────
  1 passed (5.1m)
`

// Only what failed blocks a commit. One run's findings once said 131 for a
// single failed flow; the rest were the build's warnings.
func TestE2EFindings(t *testing.T) {
	for _, tt := range []struct {
		name    string
		output  string
		count   int
		want    []string
		without []string
	}{
		{"Maestro flows", buildNoise + "[Passed] Sign in (34s)\n[Failed] Saving says so (2m) (Assertion is false: id: field-name is visible)\n[Failed] Tabs (1m) (x)\n",
			2, []string{"[Failed] Saving says so", "[Failed] Tabs"}, []string{"warning", "Google Maps", "[Passed]"}},
		{"Playwright, one failed and one flaky", playwrightReport,
			1, []string{"its dialog names the job", "Timeout 10000ms exceeded"}, []string{"opens the menu", "toBeVisible", "cannot create", "WebServer"}},
		{"a failed Xcode build", buildNoise + "/a/App.swift:3:1: error: cannot find 'x' in scope\n** BUILD FAILED **\n",
			1, []string{"The build failed", "cannot find 'x' in scope"}, []string{"warning", "Google Maps"}},
		{"a failed Gradle build", buildNoise + "FAILURE: Build failed with an exception.\n\n* What went wrong:\nExecution failed for task ':app:compile'.\n\n* Try:\n> Run with --stacktrace\n\nBUILD FAILED in 3m\n",
			1, []string{"Execution failed for task ':app:compile'"}, []string{"warning", "--stacktrace"}},
		{"neither, such as one that was killed", buildNoise + strings.Repeat("GET / 200\n", 60) + "error: script \"e2e\" exited with code 143\n",
			1, []string{"The end of its output", "exited with code 143"}, []string{"warning", "Google Maps"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			body, count := e2eFindings(tt.output)
			if count != tt.count {
				t.Errorf("count = %d, want %d", count, tt.count)
			}
			for _, want := range tt.want {
				if !strings.Contains(body, want) {
					t.Errorf("no %q in:\n%s", want, body)
				}
			}
			for _, not := range tt.without {
				if strings.Contains(body, not) {
					t.Errorf("%q does not block a commit, but is in:\n%s", not, body)
				}
			}
		})
	}
}
