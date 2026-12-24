//go:build !windows

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/milehighideas/claude-hooks/internal/commitqueue"
)

// onDemandConfig has a suite that every commit under apps/web/ runs, and two
// that run on demand; each leaves a file of its name in the returned folder.
func onDemandConfig(t *testing.T) (E2EConfig, func(name string) bool) {
	t.Helper()
	ran := t.TempDir()
	touch := func(name string) E2ESuite {
		return E2ESuite{Name: name, Paths: []string{"apps/web/"}, Command: "touch", Args: []string{filepath.Join(ran, name)}}
	}
	phone, tablet := touch("phone"), touch("tablet")
	phone.OnDemand, tablet.OnDemand = true, true
	config := E2EConfig{
		LockFile: filepath.Join(t.TempDir(), "e2e.lock"),
		Suites:   []E2ESuite{touch("web"), phone, tablet},
	}
	return config, func(name string) bool {
		_, err := os.Stat(filepath.Join(ran, name))
		return err == nil
	}
}

func TestAnOnDemandSuiteRunsOnlyWhenAskedFor(t *testing.T) {
	for _, tc := range []struct {
		name  string
		files []string
		all   bool
		only  string
		with  string
		env   string
		want  string
	}{
		{"nobody asked", []string{"apps/web/a.ts"}, false, "", "", "", "web"},
		{"with the flag", []string{"apps/web/a.ts"}, false, "", "phone", "", "web phone"},
		{"before the commit started", []string{"apps/web/a.ts"}, false, "", "", "phone,tablet", "web phone tablet"},
		{"for a commit that changes nothing of it", []string{"docs/a.txt"}, false, "", "phone", "", "phone"},
		{"named, which only limits a commit", []string{"apps/web/a.ts"}, false, "phone", "", "", ""},
		{"asked for, but limited to another", []string{"apps/web/a.ts"}, false, "web", "phone", "", "web"},
		{"--all-files", nil, true, "", "", "", "web"},
		{"--all-files that names it", nil, true, "phone", "", "", "phone"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stage := newE2ERepo(t)
			stage("apps/web/a.ts", "a")
			t.Setenv(commitqueue.WithE2EEnv, tc.env)
			config, ran := onDemandConfig(t)
			var out bytes.Buffer
			if err := checkE2E(&out, tc.files, tc.all, withAskedSuites(withNamedSuites(config, tc.only), tc.with)); err != nil {
				t.Fatalf("%v\n%s", err, out.String())
			}
			var got []string
			for _, name := range []string{"web", "phone", "tablet"} {
				if ran(name) {
					got = append(got, name)
				}
			}
			if strings.Join(got, " ") != tc.want {
				t.Errorf("ran %q, want %q\n%s", got, tc.want, out.String())
			}
		})
	}
}

func TestARequestForAnUnknownSuiteFails(t *testing.T) {
	newE2ERepo(t)
	config, _ := onDemandConfig(t)
	err := checkE2E(&bytes.Buffer{}, []string{"apps/web/a.ts"}, false, withAskedSuites(config, "phnoe"))
	if err == nil || !strings.Contains(err.Error(), "phnoe") {
		t.Errorf("error %v, want one naming the suite", err)
	}
}

// The check says that an on-demand suite does not run only once it is over, for
// the dashboard offers the suite until then.
func TestASuiteAskedForWhileOthersRunStartsAfterThem(t *testing.T) {
	stage := newE2ERepo(t)
	stage("apps/web/a.ts", "a")
	control, _ := useSteps(t)
	config, ran := onDemandConfig(t)
	dir := t.TempDir()
	started, release := filepath.Join(dir, "started"), filepath.Join(dir, "release")
	config.Suites[0].Command = "sh"
	config.Suites[0].Args = []string{"-c", "echo up > " + started + "; while [ ! -e " + release + " ]; do sleep 0.05; done"}

	result := checkE2EAsync([]string{"apps/web/a.ts"}, config)
	waitForFile(t, started)
	data, err := json.Marshal(commitqueue.RunControl{WithE2E: []string{"phone"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(control.path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(release, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	outcome := awaitE2E(t, result)
	if outcome.err != nil || !ran("phone") || ran("tablet") {
		t.Fatalf("err %v, phone ran %v, tablet ran %v\n%s", outcome.err, ran("phone"), ran("tablet"), outcome.output)
	}
	asked := strings.Index(outcome.output, "  ℹ End-to-end tests phone runs for: a request\n")
	closed := strings.Index(outcome.output, "  ℹ End-to-end tests tablet does not run: it runs only when someone asks for it\n")
	over := strings.Index(outcome.output, "Running phone end-to-end tests")
	if asked < 0 || over < asked || closed < over {
		t.Errorf("asked at %d, run at %d, closed at %d:\n%s", asked, over, closed, outcome.output)
	}
}

func TestARequestRunsASuiteThatPassedBefore(t *testing.T) {
	stage := newE2ERepo(t)
	stage("apps/web/a.ts", "a")
	config, ran := onDemandConfig(t)
	config.CachePasses = true
	config = withAskedSuites(config, "phone")
	for _, attempt := range []string{"first", "second"} {
		var out bytes.Buffer
		if err := checkE2E(&out, []string{"apps/web/a.ts"}, false, config); err != nil {
			t.Fatal(err)
		}
		if !ran("phone") {
			t.Fatalf("%s: phone did not run\n%s", attempt, out.String())
		}
		if err := os.Remove(config.Suites[1].Args[0]); err != nil {
			t.Fatal(err)
		}
	}
}

func TestASkipWinsOverARequest(t *testing.T) {
	stage := newE2ERepo(t)
	stage("apps/web/a.ts", "a")
	useSteps(t, "End-to-end tests phone")
	config, ran := onDemandConfig(t)
	if err := checkE2E(&bytes.Buffer{}, []string{"apps/web/a.ts"}, false, withAskedSuites(config, "phone")); err != nil {
		t.Fatal(err)
	}
	if ran("phone") {
		t.Error("a skipped suite ran")
	}
}
