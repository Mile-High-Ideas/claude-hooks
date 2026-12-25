//go:build !windows

package main

import (
	"bytes"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestSuiteWaitsPerSystem(t *testing.T) {
	suite := E2ESuite{Name: "android", StartAfter: []string{"portal"}, StartAfterOn: map[string][]string{"linux": {}, "darwin": {"tests"}}}
	for _, tt := range []struct {
		goos string
		want []string
		own  bool
	}{{"linux", nil, true}, {"darwin", []string{"tests"}, true}, {"windows", []string{"portal"}, false}} {
		names, own := suite.waits(tt.goos)
		if own != tt.own || !slices.Equal(names, tt.want) {
			t.Errorf("%s: %v %v, want %v %v", tt.goos, names, own, tt.want, tt.own)
		}
	}
}

// Without a list of its own for this system, no suite starts apart, and the
// check waits as a whole, as before.
func TestSuitesStartApart(t *testing.T) {
	suites := []E2ESuite{
		{Name: "portal", Paths: []string{"portal"}},
		{Name: "android", Paths: []string{"mobile"}, StartAfterOn: map[string][]string{"linux": {}}},
	}
	for _, tt := range []struct {
		name  string
		files []string
		only  []string
		goos  string
		want  bool
	}{
		{"its suite runs", []string{"mobile/a"}, nil, "linux", true},
		{"another system", []string{"mobile/a"}, nil, "darwin", false},
		{"its suite is not affected", []string{"portal/a"}, nil, "linux", false},
		{"its suite runs elsewhere", []string{"mobile/a"}, []string{"portal"}, "linux", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := suitesStartApart(E2EConfig{Suites: suites, Only: tt.only}, tt.files, false, tt.goos); got != tt.want {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestValidateStartAfterOn(t *testing.T) {
	config := func(parallel bool, on map[string][]string) E2EConfig {
		return E2EConfig{Parallel: parallel, Suites: []E2ESuite{{Name: "portal"}, {Name: "android", StartAfterOn: on}, {Name: "ios"}}}
	}
	for _, tt := range []struct {
		name    string
		config  E2EConfig
		wantErr string
	}{
		{"at once", config(true, map[string][]string{"linux": {}}), ""},
		{"a suite and a check", config(true, map[string][]string{"linux": {"portal", "tests"}}), ""},
		{"unset without parallel", config(false, nil), ""},
		{"without parallel", config(false, map[string][]string{"linux": {}}), "needs e2eConfig.parallel"},
		{"unknown system", config(true, map[string][]string{"tower": {}}), `"tower" is not one of`},
		{"a later suite", config(true, map[string][]string{"linux": {"ios"}}), "not a suite listed before android"},
		{"a typo", config(true, map[string][]string{"linux": {"test"}}), "neither a suite"},
		{"e2e itself", config(true, map[string][]string{"linux": {"e2e"}}), "neither a suite"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := validateStartAfterOn(tt.config)
			if (tt.wantErr == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), tt.wantErr)) {
				t.Errorf("err = %v, want %q", err, tt.wantErr)
			}
		})
	}
}

// turn starts waitForTurn for suite and returns a channel closed when it ends.
func turn(suite E2ESuite, config E2EConfig, done map[string]chan struct{}, out *bytes.Buffer) <-chan struct{} {
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		waitForTurn(out, suite, config, done)
	}()
	return ended
}

func isOpen(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return false
	case <-time.After(50 * time.Millisecond):
		return true
	}
}

func TestEachSuiteWaitsForItsOwn(t *testing.T) {
	useSteps(t)
	signals := newCheckSignals()
	finishTests := signals.launch("tests")
	signals.seal()
	portal := E2ESuite{Name: "portal"}
	android := E2ESuite{Name: "android", StartAfter: []string{"portal"}, StartAfterOn: map[string][]string{runtime.GOOS: {}}}
	ios := E2ESuite{Name: "ios", StartAfter: []string{"portal"}}
	config := E2EConfig{
		Suites:      []E2ESuite{portal, android, ios},
		startChecks: &startChecks{signals: signals, startAfter: []string{"tests", "convexValidation"}},
	}
	portalDone := make(chan struct{})
	done := map[string]chan struct{}{"portal": portalDone, "android": make(chan struct{}), "ios": make(chan struct{})}

	var portalOut, androidOut, iosOut bytes.Buffer
	portalTurn := turn(portal, config, done, &portalOut)
	iosTurn := turn(ios, config, done, &iosOut)
	if isOpen(turn(android, config, done, &androidOut)) || androidOut.Len() != 0 {
		t.Errorf("android waited: %s", androidOut.String())
	}
	if !isOpen(portalTurn) {
		t.Error("portal did not wait for the unit tests")
	}
	finishTests()
	<-portalTurn
	if !isOpen(iosTurn) {
		t.Error("ios did not wait for portal")
	}
	close(portalDone)
	<-iosTurn
	if got := portalOut.String(); got != "  ⏸ End-to-end tests portal starts after: tests\n" {
		t.Errorf("portal said %q", got)
	}
	if got := iosOut.String(); got != "  ⏸ End-to-end tests ios starts after: portal, tests\n" {
		t.Errorf("ios said %q", got)
	}
}

// An own order never lets a suite start before the files its pass is recorded
// for are staged.
func TestStagingChecksComeBeforeAnOwnOrder(t *testing.T) {
	pretendCPUs(t, 8)
	config := &Config{}
	config.E2E.StartAfter = []string{"tests"}
	if got := stagingChecks(config); len(got) != 0 {
		t.Errorf("without stageGenerated: %v", got)
	}
	config.Convex.StageGenerated = []string{"convex/_generated"}
	if got := stagingChecks(config); !slices.Equal(got, []string{"convexValidation"}) {
		t.Errorf("with stageGenerated: %v", got)
	}
	if got := e2eStartAfter(config); !slices.Equal(got, []string{"tests", "convexValidation"}) {
		t.Errorf("the whole check waits for %v", got)
	}
	if got := config.E2E.StartAfter; !slices.Equal(got, []string{"tests"}) {
		t.Errorf("the config changed: %v", got)
	}
}

// The whole check, with a real suite: android runs while web still does.
func TestCheckE2EOwnOrderOverlaps(t *testing.T) {
	dir := t.TempDir()
	useSteps(t)
	web := shellSuite(dir, "web", `for i in $(seq 40); do [ -e "$1/android.done" ] && exit 0; sleep 0.1; done; exit 1`)
	android := shellSuite(dir, "android", `touch "$1/android.done"`, "web")
	android.StartAfterOn = map[string][]string{runtime.GOOS: {}}
	config := E2EConfig{Parallel: true, Slots: 2, LockFile: dir + "/e2e.lock", Suites: []E2ESuite{web, android}}
	if err := checkE2E(&bytes.Buffer{}, nil, true, config); err != nil {
		t.Errorf("android waited for web: %v", err)
	}
}

// The tests may go on for minutes after another check has failed.
func TestAWaitingSuiteGivesUpWhenTheSuitesEnd(t *testing.T) {
	control, _ := useSteps(t)
	signals := newCheckSignals()
	signals.launch("tests")
	signals.seal()
	config := E2EConfig{startChecks: &startChecks{signals: signals, startAfter: []string{"tests"}}}
	var out bytes.Buffer
	waiting := turn(E2ESuite{Name: "portal"}, config, nil, &out)
	if !isOpen(waiting) {
		t.Fatal("portal did not wait for the unit tests")
	}
	control.endSuites("Typecheck failed", true)
	select {
	case <-waiting:
	case <-time.After(5 * time.Second):
		t.Error("portal still waits after the suites were ended")
	}
}
