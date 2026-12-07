package workerpool

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestProbeParsesEveryWorkerInOrder(t *testing.T) {
	ws := []Worker{worker("a", "linux", 2), worker("b", "macos", 2), worker("c", "linux", 1)}
	shell := func(ctx context.Context, host, script string, args ...string) ([]byte, error) {
		switch host {
		case "a":
			return []byte("Welcome to a\nheld=1 cpus=14 load=3.5\n"), nil
		case "b":
			return nil, errors.New("ssh b: exit status 255")
		default:
			<-ctx.Done()
			return nil, ctx.Err()
		}
	}
	got := Probe(context.Background(), ws, 50*time.Millisecond, shell)
	if len(got) != 3 {
		t.Fatalf("Probe() = %d statuses, want 3", len(got))
	}
	if !got[0].Reachable || got[0].Held != 1 || got[0].CPUs != 14 || got[0].Load1 != 3.5 {
		t.Errorf("a = %+v, want reachable, 1 held, 14 CPUs, load 3.5", got[0])
	}
	if got[1].Reachable || !strings.Contains(got[1].Error, "255") {
		t.Errorf("b = %+v, want unreachable with ssh's error", got[1])
	}
	if got[2].Reachable || !strings.Contains(got[2].Error, "no answer within") {
		t.Errorf("c = %+v, want unreachable after the timeout", got[2])
	}
}

func TestProbeRejectsAGarbledAnswer(t *testing.T) {
	shell := func(context.Context, string, string, ...string) ([]byte, error) {
		return []byte("bash: sh: command not found\n"), nil
	}
	got := Probe(context.Background(), []Worker{worker("a", "linux", 1)}, time.Second, shell)
	if got[0].Reachable {
		t.Errorf("a = %+v, want unreachable on an unexpected answer", got[0])
	}
}

// localShell runs the probe here with $HOME pointed at home, as ssh would
// run it on the worker.
func localShell(home string) Shell {
	return func(ctx context.Context, _ string, script string, args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, "sh", append([]string{"-s", "--"}, args...)...)
		cmd.Stdin = strings.NewReader(script)
		cmd.Env = append(os.Environ(), "HOME="+home)
		return cmd.Output()
	}
}

func TestProbeScriptCountsOnlyLiveLocks(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "precommit")
	lock := func(n int, pid int) {
		dir := filepath.Join(root, "slot-"+strconv.Itoa(n)+".lock")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "pid"), []byte(strconv.Itoa(pid)+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	lock(1, os.Getpid())
	lock(2, deadPID(t))
	lock(3, os.Getpid())
	// A takeover lock and a checkout are not slot locks.
	if err := os.MkdirAll(filepath.Join(root, "slot-1.lock.takeover"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "slot-1", "camcoapp"), 0o755); err != nil {
		t.Fatal(err)
	}
	got := Probe(context.Background(), []Worker{worker("here", "linux", 4)}, 5*time.Second, localShell(home))
	if !got[0].Reachable || got[0].Held != 2 || got[0].CPUs < 1 {
		t.Errorf("probe = %+v, want 2 live locks held and a CPU count", got[0])
	}
}

func TestProbeScriptWithNoRootYet(t *testing.T) {
	got := Probe(context.Background(), []Worker{worker("here", "linux", 2)}, 5*time.Second, localShell(t.TempDir()))
	if !got[0].Reachable || got[0].Held != 0 {
		t.Errorf("probe = %+v, want reachable with nothing held", got[0])
	}
}

// deadPID is the pid of a process that has exited.
func deadPID(t *testing.T) int {
	t.Helper()
	cmd := exec.Command("true")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	return cmd.Process.Pid
}
