//go:build windows

package commitqueue

import "errors"

// isCommitQueueProcess cannot be checked here, so nothing is signalled.
func isCommitQueueProcess(int) bool { return false }

// terminate is unsupported: Windows has no SIGTERM to send a runner.
func terminate(int) error { return errors.New("stopping a run is not supported on Windows") }
