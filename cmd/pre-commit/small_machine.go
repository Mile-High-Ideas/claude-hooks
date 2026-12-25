package main

import "runtime"

// smallMachineCPUs is the most CPUs a machine has where heavy checks take
// turns. Several at once gain nothing there. They run past their time limits
// and need more memory than such a machine has: camcoapp's four type checks
// took over 16 GB, and the system killed them.
const smallMachineCPUs = 4

// machineCPUs is a variable so that tests can pretend to be another machine.
var machineCPUs = runtime.NumCPU

func smallMachine() bool { return machineCPUs() <= smallMachineCPUs }

// typechecksAtOnce is how many of the apps' type checks may run together.
func typechecksAtOnce(apps int) int {
	if smallMachine() {
		return 1
	}
	return max(apps, 1)
}

// heavyChecksBefore is the checks that the check named key waits for on a small
// machine, besides those configured: oracles come after the unit tests, and the
// end-to-end suites after everything that takes minutes.
func heavyChecksBefore(key string) []string {
	if !smallMachine() {
		return nil
	}
	switch key {
	case "oracles":
		return []string{"tests"}
	case "e2e":
		return []string{"tests", "typecheck", "oracles"}
	}
	return nil
}
