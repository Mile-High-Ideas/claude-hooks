package workerpool

import (
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Status is what a probe found on one worker.
type Status struct {
	Worker Worker `json:"worker"`
	// Reachable is false when ssh failed or did not answer in time.
	Reachable bool `json:"reachable"`
	// Held is how many of its slot locks a live run holds, from any repo.
	Held int `json:"held"`
	// CPUs and Load1 (one-minute load average) break ties between workers
	// with the same share of slots free; zero when unknown.
	CPUs  int     `json:"cpus"`
	Load1 float64 `json:"load1"`
	// Error says why an unreachable worker was unreachable.
	Error string `json:"error,omitempty"`
}

// Free is how many of the worker's slots no live run holds.
func (s Status) Free() int {
	if free := s.Worker.Slots - s.Held; free > 0 {
		return free
	}
	return 0
}

// probeScript runs on the worker under sh with its root as $1. It counts
// the slot locks whose owner is alive, the same test the worker's slot
// takeover uses, so a lock left by a dropped ssh session counts as free.
const probeScript = `root="$HOME/$1"; held=0
for d in "$root"/slot-*.lock; do
  [ -d "$d" ] || continue
  pid=$(cat "$d/pid" 2>/dev/null)
  [ -n "$pid" ] && kill -0 "$pid" 2>/dev/null && held=$((held + 1))
done
cpus=$(nproc 2>/dev/null || sysctl -n hw.ncpu 2>/dev/null || getconf _NPROCESSORS_ONLN 2>/dev/null || echo 0)
load=$(cut -d' ' -f1 /proc/loadavg 2>/dev/null || sysctl -n vm.loadavg 2>/dev/null | awk '{print $2}')
echo "held=$held cpus=$cpus load=${load:-0}"
`

// Shell runs script on host under sh with args, and returns its stdout.
// Probe uses SSHShell; tests replace it.
type Shell func(ctx context.Context, host, script string, args ...string) ([]byte, error)

// SSHShell runs the script over ssh in batch mode, so a host that wants a
// password fails at once instead of prompting.
func SSHShell(ctx context.Context, host, script string, args ...string) ([]byte, error) {
	connect := "4"
	if deadline, ok := ctx.Deadline(); ok {
		if secs := int(time.Until(deadline).Seconds()); secs >= 1 {
			connect = strconv.Itoa(secs)
		}
	}
	sshArgs := []string{"-o", "BatchMode=yes", "-o", "ConnectTimeout=" + connect, host, "sh", "-s", "--"}
	cmd := exec.CommandContext(ctx, "ssh", append(sshArgs, args...)...)
	cmd.Stdin = strings.NewReader(script)
	// ssh can keep its pipes open past a kill (a ControlMaster, a stuck
	// tunnel); stop waiting for them shortly after the deadline.
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("ssh %s: %w", host, err)
	}
	return out, nil
}

// Probe asks every worker, at once, how many of its slots are held, giving
// each at most timeout. The statuses come back in the workers' order.
func Probe(ctx context.Context, workers []Worker, timeout time.Duration, shell Shell) []Status {
	statuses := make([]Status, len(workers))
	var wg sync.WaitGroup
	for i, w := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			statuses[i] = probeOne(ctx, w, timeout, shell)
		}()
	}
	wg.Wait()
	return statuses
}

func probeOne(ctx context.Context, w Worker, timeout time.Duration, shell Shell) Status {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	st := Status{Worker: w}
	out, err := shell(ctx, w.Host, probeScript, w.Root)
	if err != nil {
		st.Error = err.Error()
		if ctx.Err() != nil {
			st.Error = fmt.Sprintf("no answer within %s", timeout)
		}
		return st
	}
	if err := parseProbe(string(out), &st); err != nil {
		st.Error = err.Error()
		return st
	}
	st.Reachable = true
	return st
}

// parseProbe reads the probe's "held=N cpus=N load=F" line.
func parseProbe(out string, st *Status) error {
	fields := map[string]string{}
	for _, kv := range strings.Fields(lastLine(out)) {
		if k, v, ok := strings.Cut(kv, "="); ok {
			fields[k] = v
		}
	}
	held, err := strconv.Atoi(fields["held"])
	if err != nil {
		return fmt.Errorf("unexpected probe answer %q", strings.TrimSpace(out))
	}
	st.Held = held
	st.CPUs, _ = strconv.Atoi(fields["cpus"])
	st.Load1, _ = strconv.ParseFloat(fields["load"], 64)
	return nil
}

// lastLine skips anything a login profile printed before the probe's line.
func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return lines[len(lines)-1]
}
