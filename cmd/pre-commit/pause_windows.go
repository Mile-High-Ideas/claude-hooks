//go:build windows

package main

import "errors"

// errNoFreeze: Windows has no SIGSTOP. A pause there only holds back steps
// that have not started.
var errNoFreeze = errors.New("freezing processes is not supported on Windows")

func listProcesses() []processEntry { return nil }

func stopProcess(int) error { return errNoFreeze }

func continueProcess(int) error { return errNoFreeze }
