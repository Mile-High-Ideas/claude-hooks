package queuedash

// SkipReach is whether a skip or a pause asked now reaches a run's checks.
type SkipReach string

// How a skip reaches a run.
const (
	// SkipReachNow: its checks read the run's control file as it changes.
	SkipReachNow SkipReach = "now"
	// SkipReachStarting: its worker has not started yet. What is asked now is
	// kept, and its checks there read it when they start.
	SkipReachStarting SkipReach = "starting"
	// SkipReachNever: its worker's checks never see what is asked now, because
	// the repository's hook does not pass it on. Checks on this machine do.
	SkipReachNever SkipReach = "never"
)

// skipReachOf tells how a skip reaches a running run. The hook marks a remote
// run (Where.LiveSkips) only once its worker is up. Until then, the repository's
// newest run that got as far as a worker says whether its hook does so at all;
// with none to go by, it is taken to. history is newest first.
func skipReachOf(run Run, history []Run) SkipReach {
	if run.Where == nil || run.Where.Location != LocationRemote || run.Where.LiveSkips {
		return SkipReachNow
	}
	if workerStarted(run) {
		return SkipReachNever
	}
	for _, past := range history {
		if past.RepoKey == run.RepoKey && workerStarted(past) {
			if past.Where.LiveSkips {
				return SkipReachStarting
			}
			return SkipReachNever
		}
	}
	return SkipReachStarting
}

// workerStarted reports whether a check of run started on a remote worker.
func workerStarted(run Run) bool {
	for _, step := range run.Steps {
		if step.StartedAt != nil && step.Where != nil && step.Where.Location == LocationRemote {
			return true
		}
	}
	return false
}
