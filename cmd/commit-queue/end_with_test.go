//go:build !windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// watchedRun is a run that ends its watcher when it is told to end, as the
// worker library's exit trap does, and has a child that ignores SIGTERM.
const watchedRun = `
trap 'kill "$(cat "$DIR/watcher")"; echo told > "$DIR/told"; exit 0' TERM
(trap "" TERM; exec sleep 300) &
echo $! > "$DIR/child.new" && mv "$DIR/child.new" "$DIR/child"
while :; do sleep 0.1; done
`

// The run being ended must not end end-with first: what end-with has frozen
// would stay frozen, and what ignores SIGTERM would stay for good.
func TestEndWithOutlivesTheRunItEnds(t *testing.T) {
	dir := t.TempDir()
	root := exec.Command("sh", "-c", watchedRun)
	root.Env = append(os.Environ(), "DIR="+dir)
	startInOwnProcessGroup(root)
	if err := root.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { _ = root.Wait() }()
	t.Cleanup(func() { _ = killGroup(root) })
	appears := func(name string) string {
		t.Helper()
		var text string
		waitFor(t, 10*time.Second, name, func() bool {
			data, err := os.ReadFile(filepath.Join(dir, name))
			text = strings.TrimSpace(string(data))
			return err == nil && text != ""
		})
		return text
	}
	child, err := strconv.Atoi(appears("child"))
	if err != nil {
		t.Fatal(err)
	}

	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	watcher := exec.Command(builtBinary(t, "commit-queue"), "worker", "end-with", strconv.Itoa(root.Process.Pid))
	watcher.Stdout = write
	if err := watcher.Start(); err != nil {
		t.Fatal(err)
	}
	_ = write.Close()
	exited := make(chan error, 1)
	go func() { exited <- watcher.Wait() }()
	t.Cleanup(func() { _ = watcher.Process.Kill() })
	writeFile(t, filepath.Join(dir, "watcher"), strconv.Itoa(watcher.Process.Pid))

	_ = read.Close()

	appears("told")
	select {
	case err := <-exited:
		t.Fatalf("end-with ended (%v) while a process of the run was still there", err)
	case <-time.After(time.Second):
	}
	if err := syscall.Kill(child, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-exited:
		if err != nil {
			t.Errorf("end-with: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Error("end-with went on after the whole run had ended")
	}
}
