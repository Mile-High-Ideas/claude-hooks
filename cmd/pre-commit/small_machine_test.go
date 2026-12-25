package main

import (
	"bytes"
	"path/filepath"
	"slices"
	"testing"
)

// pretendCPUs makes the code under test see a machine with n CPUs.
func pretendCPUs(t *testing.T, n int) {
	t.Helper()
	real := machineCPUs
	machineCPUs = func() int { return n }
	t.Cleanup(func() { machineCPUs = real })
}

func TestTsgoUsesOneCheckerOnASmallMachine(t *testing.T) {
	app := appWithCompiler(t, "exit 0")
	tsgo := true
	for cpus, want := range map[int]bool{2: true, 4: true, 8: false} {
		pretendCPUs(t, cpus)
		cmd, ok := buildTypecheckCmd("bun", "web", app, TypecheckFilter{UseTsgo: &tsgo})
		if !ok {
			t.Fatal("the installed compiler was not found")
		}
		if got := slices.Contains(cmd.Args, "--checkers"); got != want {
			t.Errorf("%d CPUs: --checkers passed = %v, want %v (%v)", cpus, got, want, cmd.Args)
		}
	}
}

// Each stand-in compiler fails if another one is running beside it.
func TestTypechecksTakeTurnsOnASmallMachine(t *testing.T) {
	pretendCPUs(t, 4)
	lock := filepath.Join(t.TempDir(), "running")
	script := "mkdir '" + lock + "' || exit 9\nsleep 0.1\nrmdir '" + lock + "'\n"
	tsgo := true
	apps := map[string]AppConfig{}
	files := map[string][]string{}
	for _, name := range []string{"web", "api", "admin"} {
		apps[name] = AppConfig{Path: appWithCompiler(t, script), Filter: name}
		files[name] = []string{"a.ts"}
	}
	var out bytes.Buffer
	if err := runTypecheckTo(&out, apps, files, true, TypecheckFilter{UseTsgo: &tsgo}, true, "bun"); err != nil {
		t.Fatalf("two type checks ran at once: %v\n%s", err, out.String())
	}
}

func TestHeavyChecksTakeTurnsOnlyOnASmallMachine(t *testing.T) {
	config := &Config{E2E: E2EConfig{StartAfter: []string{"tests", "convexValidation"}}}

	pretendCPUs(t, 8)
	if got := e2eStartAfter(config); !slices.Equal(got, config.E2E.StartAfter) {
		t.Errorf("8 CPUs: e2e waits for %v, want only what is configured", got)
	}
	if got := heavyChecksBefore("oracles"); got != nil {
		t.Errorf("8 CPUs: oracles wait for %v", got)
	}

	pretendCPUs(t, 4)
	want := []string{"tests", "convexValidation", "typecheck", "oracles"}
	if got := e2eStartAfter(config); !slices.Equal(got, want) {
		t.Errorf("4 CPUs: e2e waits for %v, want %v", got, want)
	}
	if got := heavyChecksBefore("oracles"); !slices.Equal(got, []string{"tests"}) {
		t.Errorf("4 CPUs: oracles wait for %v", got)
	}
	if got := heavyChecksBefore("tests"); got != nil {
		t.Errorf("4 CPUs: tests wait for %v, so the checks wait for each other", got)
	}
}
