//go:build linux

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
	poll, err := syscall.EpollCreate1(syscall.EPOLL_CLOEXEC)
	if err != nil {
		return false, fmt.Errorf("epoll: %w", err)
	}
	defer func() { _ = syscall.Close(poll) }()
	fd := int(file.Fd())
	// No events asked: an error and a hang-up are always reported.
	if err := syscall.EpollCtl(poll, syscall.EPOLL_CTL_ADD, fd, &syscall.EpollEvent{Fd: int32(fd)}); err != nil {
		return false, fmt.Errorf("watch the output: %w", err)
	}
	events := make([]syscall.EpollEvent, 1)
	for !stop() {
		n, err := syscall.EpollWait(poll, events, 1000)
		if err != nil && !errors.Is(err, syscall.EINTR) {
			return false, fmt.Errorf("epoll: %w", err)
		}
		if n > 0 && events[0].Events&(syscall.EPOLLERR|syscall.EPOLLHUP) != 0 {
			return true, nil
		}
	}
	return false, nil
}
