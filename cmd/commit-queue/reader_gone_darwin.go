//go:build darwin

package main

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

// waitForReaderGone waits until nobody can read what is written to file (a
// pipe or a socket), and returns true, or until stop says so, and returns
// false. stop is asked every second.
func waitForReaderGone(file *os.File, stop func() bool) (bool, error) {
	queue, err := syscall.Kqueue()
	if err != nil {
		return false, fmt.Errorf("kqueue: %w", err)
	}
	defer func() { _ = syscall.Close(queue) }()
	// EV_CLEAR: reported when something changes, not all the time while the
	// output can take more.
	change := []syscall.Kevent_t{{
		Ident:  uint64(file.Fd()),
		Filter: syscall.EVFILT_WRITE,
		Flags:  syscall.EV_ADD | syscall.EV_CLEAR,
	}}
	events := make([]syscall.Kevent_t, 1)
	second := syscall.Timespec{Sec: 1}
	for !stop() {
		n, err := syscall.Kevent(queue, change, events, &second)
		change = nil
		if err != nil && !errors.Is(err, syscall.EINTR) {
			return false, fmt.Errorf("watch the output: %w", err)
		}
		if n > 0 && events[0].Flags&syscall.EV_ERROR != 0 {
			return false, fmt.Errorf("watch the output: %w", syscall.Errno(events[0].Data))
		}
		if n > 0 && events[0].Flags&syscall.EV_EOF != 0 {
			return true, nil
		}
	}
	return false, nil
}
