package main

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestCheckSignalsRunning(t *testing.T) {
	tests := []struct {
		name     string
		launched []string
		ask      []string
		want     []string
	}{
		{"all launched", []string{"tests", "convexValidation", "lint"}, []string{"tests", "convexValidation"}, []string{"tests", "convexValidation"}},
		{"one skipped or off", []string{"lint", "tests"}, []string{"tests", "convexValidation"}, []string{"tests"}},
		{"none launched", []string{"lint"}, []string{"tests", "convexValidation"}, nil},
		{"nothing asked", []string{"tests"}, nil, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			signals := newCheckSignals()
			for _, key := range tt.launched {
				signals.launch(key)
			}
			signals.seal()
			if got := signals.running(tt.ask); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("running(%v) = %v, want %v", tt.ask, got, tt.want)
			}
		})
	}
}

// The e2e check is launched before the checks it waits for, as in run():
// it must still wait for them once every check is dispatched.
func TestWaitForE2EStartWaitsForChecksLaunchedLater(t *testing.T) {
	signals := newCheckSignals()
	e2eStarted := make(chan struct{})
	var out bytes.Buffer
	go func() {
		waitForE2EStart(&out, signals, []string{"tests", "convexValidation"})
		close(e2eStarted)
	}()

	finishTests := signals.launch("tests")
	finishConvex := signals.launch("convexValidation")
	signals.seal()

	finishTests()
	assertBlocked(t, e2eStarted, "e2e started while convexValidation was still running")
	// A failing check finishes like a passing one: e2e still starts.
	finishConvex()
	assertStarted(t, e2eStarted)
	if got := out.String(); !strings.Contains(got, "start after: tests, convexValidation") {
		t.Errorf("output %q does not say what e2e waits for", got)
	}
}

func TestWaitForE2EStartSkipsChecksNotRunning(t *testing.T) {
	signals := newCheckSignals()
	signals.launch("lint")
	signals.seal()
	var out bytes.Buffer
	done := make(chan struct{})
	go func() {
		waitForE2EStart(&out, signals, []string{"tests"})
		close(done)
	}()
	assertStarted(t, done)
	if out.Len() != 0 {
		t.Errorf("printed %q although nothing was waited for", out.String())
	}
}

func TestWaitForE2EStartWithoutStartAfterNeverBlocks(t *testing.T) {
	signals := newCheckSignals() // never sealed: must not be needed
	done := make(chan struct{})
	go func() {
		waitForE2EStart(&bytes.Buffer{}, signals, nil)
		close(done)
	}()
	assertStarted(t, done)
}

func TestValidateStartAfter(t *testing.T) {
	tests := []struct {
		name    string
		names   []string
		wantErr string
	}{
		{"empty", nil, ""},
		{"known features", []string{"tests", "convexValidation", "testCoverage"}, ""},
		{"typo", []string{"test"}, `"test" is not a feature`},
		{"itself", []string{"e2e"}, "cannot wait for itself"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateStartAfter(tt.names)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("error = %v, want one containing %q", err, tt.wantErr)
			}
		})
	}
}

func TestLaunchFinishIsIdempotent(t *testing.T) {
	signals := newCheckSignals()
	finish := signals.launch("tests")
	finish()
	finish() // a second call must not panic on a closed channel
	signals.seal()
	signals.waitFor([]string{"tests"})
}

func assertBlocked(t *testing.T, ch <-chan struct{}, msg string) {
	t.Helper()
	select {
	case <-ch:
		t.Fatal(msg)
	case <-time.After(50 * time.Millisecond):
	}
}

func assertStarted(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(2 * time.Second):
		t.Fatal("e2e never started")
	}
}
