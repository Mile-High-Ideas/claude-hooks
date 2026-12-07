package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/milehighideas/claude-hooks/internal/commitqueue"
	"github.com/milehighideas/claude-hooks/internal/workerpool"
)

// fakeProbes answers each host's probe from answers; a missing host is
// unreachable.
func fakeProbes(t *testing.T, answers map[string]string) {
	t.Helper()
	prev := probeShell
	probeShell = func(_ context.Context, host, _ string, _ ...string) ([]byte, error) {
		if a, ok := answers[host]; ok {
			return []byte(a), nil
		}
		return nil, errors.New("ssh " + host + ": exit status 255")
	}
	t.Cleanup(func() { probeShell = prev })
}

const twoWorkers = `{"workers":[
  {"name":"tower-ci","host":"tower-ci","label":"Tower","slots":2,"os":"linux","capabilities":["android-e2e"]},
  {"name":"m1-ci","host":"m1-ci","label":"M1","slots":2,"os":"macos","capabilities":["ios-e2e"],"root":"ci/pre commit"}
]}`

func workersFile(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "workers.json")
	writeFile(t, path, body)
	return path
}

// evalEnv runs the assignments pick printed through sh and returns the
// variables, proving the output is safe to eval.
func evalEnv(t *testing.T, assignments string) map[string]string {
	t.Helper()
	script := assignments + `
for v in WORKER_NAME WORKER_HOST WORKER_LABEL WORKER_ROOT WORKER_SLOTS WORKER_OS WORKER_CAPABILITIES WORKER_REASON; do
  eval "printf '%s=%s\n' \"$v\" \"\${$v-}\""
done`
	out, err := exec.Command("sh", "-c", script).CombinedOutput()
	if err != nil {
		t.Fatalf("sh: %v\n%s", err, out)
	}
	vars := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		k, v, _ := strings.Cut(line, "=")
		vars[k] = v
	}
	return vars
}

func TestWorkerPickPrintsTheChosenWorker(t *testing.T) {
	fakeProbes(t, map[string]string{"tower-ci": "held=2 cpus=14 load=9", "m1-ci": "held=0 cpus=10 load=1"})
	var out, errOut bytes.Buffer
	code := dispatch([]string{"worker", "pick", "--file", workersFile(t, twoWorkers)}, &out, &errOut)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	vars := evalEnv(t, out.String())
	want := map[string]string{
		"WORKER_NAME": "m1-ci", "WORKER_HOST": "m1-ci", "WORKER_LABEL": "M1", "WORKER_ROOT": "ci/pre commit",
		"WORKER_SLOTS": "2", "WORKER_OS": "macos", "WORKER_CAPABILITIES": "ios-e2e",
	}
	for k, v := range want {
		if vars[k] != v {
			t.Errorf("%s = %q, want %q", k, vars[k], v)
		}
	}
	if !strings.Contains(vars["WORKER_REASON"], "m1-ci 2 of 2 slots free") {
		t.Errorf("WORKER_REASON = %q", vars["WORKER_REASON"])
	}
}

func TestWorkerPickHonoursNeedsAndPrefer(t *testing.T) {
	fakeProbes(t, map[string]string{"tower-ci": "held=1 cpus=14 load=9", "m1-ci": "held=0 cpus=10 load=0"})
	file := workersFile(t, twoWorkers)
	var out bytes.Buffer
	if code := dispatch([]string{"worker", "pick", "--file", file, "--prefer", "android-e2e"}, &out, &bytes.Buffer{}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if got := evalEnv(t, out.String())["WORKER_NAME"]; got != "tower-ci" {
		t.Errorf("with --prefer android-e2e picked %q, want tower-ci", got)
	}
	out.Reset()
	if code := dispatch([]string{"worker", "pick", "--file", file, "--needs", "macos,ios-e2e"}, &out, &bytes.Buffer{}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if got := evalEnv(t, out.String())["WORKER_NAME"]; got != "m1-ci" {
		t.Errorf("with --needs macos,ios-e2e picked %q, want m1-ci", got)
	}
}

func TestWorkerPickStaysLocalWhenNobodyIsFree(t *testing.T) {
	fakeProbes(t, map[string]string{"tower-ci": "held=2 cpus=14 load=9"})
	var out bytes.Buffer
	if code := dispatch([]string{"worker", "pick", "--file", workersFile(t, twoWorkers)}, &out, &bytes.Buffer{}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	vars := evalEnv(t, out.String())
	if vars["WORKER_NAME"] != "" || vars["WORKER_HOST"] != "" {
		t.Errorf("picked %q, want local", vars["WORKER_NAME"])
	}
	if vars["WORKER_REASON"] != "auto: m1-ci unreachable; busy: tower-ci 2/2" {
		t.Errorf("WORKER_REASON = %q", vars["WORKER_REASON"])
	}
}

func TestWorkerPickJSON(t *testing.T) {
	fakeProbes(t, map[string]string{"tower-ci": "held=0 cpus=14 load=0"})
	var out bytes.Buffer
	if code := dispatch([]string{"worker", "pick", "--json", "--file", workersFile(t, twoWorkers)}, &out, &bytes.Buffer{}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	var choice workerpool.Choice
	if err := json.Unmarshal(out.Bytes(), &choice); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out.String())
	}
	if choice.Worker == nil || choice.Worker.Name != "tower-ci" || choice.Free != 2 {
		t.Errorf("choice = %+v", choice)
	}
}

func TestWorkerPickWithoutAWorkersFileExits3(t *testing.T) {
	t.Setenv(workerpool.WorkersFileEnv, filepath.Join(t.TempDir(), "none.json"))
	var out, errOut bytes.Buffer
	if code := dispatch([]string{"worker", "pick"}, &out, &errOut); code != exitNotConfigured {
		t.Errorf("exit %d, want %d", code, exitNotConfigured)
	}
	if out.Len() != 0 {
		t.Errorf("printed %q, want nothing on stdout", out.String())
	}
}

func TestWorkerPickWithABrokenWorkersFileFails(t *testing.T) {
	var errOut bytes.Buffer
	code := dispatch([]string{"worker", "pick", "--file", workersFile(t, `{"workers":[{"name":"a"}]}`)}, &bytes.Buffer{}, &errOut)
	if code != 1 || !strings.Contains(errOut.String(), "no host") {
		t.Errorf("exit %d, stderr %q; want 1 naming the problem", code, errOut.String())
	}
}

func TestWorkerList(t *testing.T) {
	fakeProbes(t, map[string]string{"tower-ci": "held=1 cpus=14 load=3.5"})
	var out bytes.Buffer
	if code := dispatch([]string{"worker", "list", "--file", workersFile(t, twoWorkers)}, &out, &bytes.Buffer{}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	text := out.String()
	if !strings.Contains(text, "1/2 held, load 3.5 on 14 CPUs") || !strings.Contains(text, "unreachable: ssh m1-ci") {
		t.Errorf("list = %q", text)
	}
}

func TestWorkerLibPrintsTheLibrary(t *testing.T) {
	var out bytes.Buffer
	if code := dispatch([]string{"worker", "lib"}, &out, &bytes.Buffer{}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(out.String(), "worker_acquire_slot()") {
		t.Errorf("lib output lacks worker_acquire_slot")
	}
	if err := exec.Command("bash", "-n", "-c", out.String()).Run(); err != nil {
		t.Errorf("bash -n: %v", err)
	}
}

func TestWorkerUnknownSubcommand(t *testing.T) {
	if code := dispatch([]string{"worker", "nope"}, &bytes.Buffer{}, &bytes.Buffer{}); code != 2 {
		t.Errorf("exit %d, want 2", code)
	}
}

func TestHandoffFreesTheRunsSlot(t *testing.T) {
	dir := isolate(t)
	repo := newRepo(t)
	chdir(t, repo)
	q, _, info, err := openQueue(".", 1)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := q.Acquire(ctx, commitqueue.Caller{Name: "issue-1", Repo: info.CommonDir}, nil, nil); err != nil {
		t.Fatal(err)
	}
	t.Setenv(runMarkerEnv, "issue-1")
	var out, errOut bytes.Buffer
	if code := dispatch([]string{"handoff", "Tower"}, &out, &errOut); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "issue-1 handed slot-1 back; its checks run on Tower") {
		t.Errorf("output = %q", out.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "slots", "slot-1.json")); !os.IsNotExist(err) {
		t.Errorf("slot-1.json still held: %v", err)
	}
	if !holdsSlot("issue-1") {
		t.Error("holds issue-1 = false after handoff; require must still accept the run")
	}

	var status bytes.Buffer
	if code := dispatch([]string{"status"}, &status, &bytes.Buffer{}); code != 0 {
		t.Fatalf("status exit %d", code)
	}
	if !strings.Contains(status.String(), "0 of 2 slots held · 1 on workers") || !strings.Contains(status.String(), "remote  ") {
		t.Errorf("status = %q", status.String())
	}
}

func TestHandoffOutsideAQueuedRunDoesNothing(t *testing.T) {
	isolate(t)
	chdir(t, newRepo(t))
	t.Setenv(runMarkerEnv, "")
	var out, errOut bytes.Buffer
	if code := dispatch([]string{"handoff", "Tower"}, &out, &errOut); code != 0 || out.Len() != 0 || errOut.Len() != 0 {
		t.Errorf("exit %d, out %q, err %q; want a silent 0", code, out.String(), errOut.String())
	}
}

func TestHandoffWithoutASlotFails(t *testing.T) {
	isolate(t)
	chdir(t, newRepo(t))
	t.Setenv(runMarkerEnv, "ghost")
	var errOut bytes.Buffer
	if code := dispatch([]string{"handoff", "Tower"}, &bytes.Buffer{}, &errOut); code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	if !strings.Contains(errOut.String(), "holds no slot") {
		t.Errorf("stderr = %q", errOut.String())
	}
}

func TestWorkerPickWhenBusyWait(t *testing.T) {
	fakeProbes(t, map[string]string{"tower-ci": "held=2 cpus=14 load=9"})
	var out bytes.Buffer
	args := []string{"worker", "pick", "--when-busy", "wait", "--file", workersFile(t, twoWorkers)}
	if code := dispatch(args, &out, &bytes.Buffer{}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if got := evalEnv(t, out.String())["WORKER_NAME"]; got != "tower-ci" {
		t.Errorf("--when-busy wait picked %q, want the busy tower-ci", got)
	}
	if code := dispatch([]string{"worker", "pick", "--when-busy", "never"}, &bytes.Buffer{}, &bytes.Buffer{}); code != 2 {
		t.Errorf("--when-busy never: exit %d, want 2", code)
	}
}
