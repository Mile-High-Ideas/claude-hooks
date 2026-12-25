package main

import (
	"errors"
	"fmt"
	"os/exec"
)

// lastCompilerExitCode is the highest exit code tsc and tsgo use for an
// outcome of their own. Anything else is a crash or a kill.
const lastCompilerExitCode = 5

// compilerUnfinished says whether a type check without a reported error really
// was one. The compiler fails without naming a file when it is killed, crashes
// or can't read its config, and then it checked nothing. parsed counts every
// error it did name, filtered ones included: those explain an ordinary failure.
func compilerUnfinished(runErr error, parsed int) error {
	if runErr == nil {
		return nil
	}
	var exit *exec.ExitError
	if !errors.As(runErr, &exit) {
		return fmt.Errorf("the type check could not run: %w", runErr)
	}
	code := exit.ExitCode() // -1 when a signal ended it
	if parsed > 0 && code > 0 && code <= lastCompilerExitCode {
		return nil
	}
	return fmt.Errorf("the type check did not finish (%w), so nothing is known about this code; a kill usually means the machine ran out of memory", runErr)
}
