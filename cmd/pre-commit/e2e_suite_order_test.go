//go:build !windows

package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

// shellSuite runs script with sh, passing dir as $1.
func shellSuite(dir, name, script string, startAfter ...string) E2ESuite {
	return E2ESuite{
		Name:           name,
		Paths:          []string{"apps/" + name},
		Command:        "sh",
		Args:           []string{"-c", script, "sh", dir},
		TimeoutSeconds: 5,
		StartAfter:     startAfter,
	}
}

func TestCheckE2ESuiteStartAfter(t *testing.T) {
	// web takes a moment, then leaves web.done (and fails when told to).
	web := `sleep 0.3; touch "$1/web.done"; [ ! -e "$1/web.fail" ]`
	// android passes only if web already finished when it starts.
	android := `[ -e "$1/web.done" ]`
	// ios passes only if it overlaps web: it must start before web.done.
	ios := `[ ! -e "$1/web.done" ]`

	tests := []struct {
		name      string
		files     []string
		webFails  bool
		wantErr   []string
		noErrFrom []string
	}{
		{
			name:  "a suite waits for the suites it names; the others still overlap",
			files: []string{"apps/web/a.ts", "apps/android/b.ts", "apps/ios/c.ts"},
		},
		{
			name:  "a named suite that is not running this time is not waited for",
			files: []string{"apps/android/b.ts"},
			// web never runs, so android starts at once and finds no web.done.
			wantErr: []string{"android:"},
		},
		{
			name:      "a suite still starts after the suite it names fails",
			files:     []string{"apps/web/a.ts", "apps/android/b.ts"},
			webFails:  true,
			wantErr:   []string{"web:"},
			noErrFrom: []string{"android:"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if tt.webFails {
				writeFile(t, filepath.Join(dir, "web.fail"), "")
			}
			config := E2EConfig{
				LockFile: filepath.Join(dir, "e2e.lock"),
				Slots:    3,
				Parallel: true,
				Suites: []E2ESuite{
					shellSuite(dir, "web", web),
					shellSuite(dir, "ios", ios),
					shellSuite(dir, "android", android, "web"),
				},
			}

			var out bytes.Buffer
			err := checkE2E(&out, tt.files, false, config)

			if len(tt.wantErr) == 0 && err != nil {
				t.Fatalf("expected every suite to pass, got %v\n%s", err, out.String())
			}
			for _, want := range tt.wantErr {
				if err == nil || !strings.Contains(err.Error(), want) {
					t.Errorf("expected an error containing %q, got %v", want, err)
				}
			}
			for _, unwanted := range tt.noErrFrom {
				if err != nil && strings.Contains(err.Error(), unwanted) {
					t.Errorf("expected no %q failure, got %v", unwanted, err)
				}
			}
		})
	}
}

func TestCheckE2ESuiteStartAfterSaysWhatItWaitsFor(t *testing.T) {
	dir := t.TempDir()
	config := E2EConfig{
		LockFile: filepath.Join(dir, "e2e.lock"),
		Slots:    2,
		Parallel: true,
		Suites: []E2ESuite{
			shellSuite(dir, "web", "true"),
			shellSuite(dir, "android", "true", "web"),
		},
	}

	var out bytes.Buffer
	if err := checkE2E(&out, []string{"apps/web/a.ts", "apps/android/b.ts"}, false, config); err != nil {
		t.Fatalf("checkE2E: %v", err)
	}

	if want := "End-to-end tests android starts after: web"; !strings.Contains(out.String(), want) {
		t.Errorf("output lacks %q:\n%s", want, out.String())
	}
}

func TestValidateSuiteStartAfter(t *testing.T) {
	suites := func(android ...string) []E2ESuite {
		return []E2ESuite{
			{Name: "web"},
			{Name: "android", StartAfter: android},
			{Name: "ios"},
		}
	}
	tests := []struct {
		name    string
		suites  []E2ESuite
		wantErr string
	}{
		{"an earlier suite is allowed", suites("web"), ""},
		{"no startAfter is allowed", suites(), ""},
		{"an unknown suite is rejected", suites("wbe"), `"wbe" is not a suite listed before android`},
		{"the suite itself is rejected", suites("android"), `"android" is not a suite listed before android`},
		{"a later suite is rejected", suites("ios"), `"ios" is not a suite listed before android`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateSuiteStartAfter(tt.suites)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("expected no error, got %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("expected an error containing %q, got %v", tt.wantErr, err)
			}
		})
	}
}
