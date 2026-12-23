package queuedash

import (
	"os"
	"path/filepath"
)

// StepsFileSuffix ends the name of the file that a run's pre-commit adds its
// step lines to as they happen, beside <name>.log. The log can lack them until
// the run is nearly over: a hook that runs part of its checks beside another
// part may print that part's output only at the end.
const StepsFileSuffix = ".steps"

// StepsFile is the path of run name's steps file in a repo's runs dir.
func StepsFile(runsDir, name string) string {
	return filepath.Join(runsDir, name+StepsFileSuffix)
}

// readStepsFile reads a run's steps file; none is no text.
func readStepsFile(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(data)
}

// addStepsNotLogged adds to log the steps, and skips, that only steps, the
// run's steps file, has. For a step both have, the log's word counts.
func addStepsNotLogged(log *ParsedLog, steps string) {
	if steps == "" {
		return
	}
	logged := make(map[string]bool, len(log.Steps))
	for _, step := range log.Steps {
		logged[step.Name] = true
	}
	early := ParseLog(steps)
	for step, label := range early.Labels {
		log.label(step, label)
	}
	for step, holders := range early.SlotHolders {
		log.waitsForSlot(step, holders)
	}
	for _, step := range early.Steps {
		if !logged[step.Name] {
			log.Steps = append(log.Steps, step)
		}
	}
	for _, step := range early.SkippedOnRequest {
		addSkippedOnRequest(log, step)
	}
}
