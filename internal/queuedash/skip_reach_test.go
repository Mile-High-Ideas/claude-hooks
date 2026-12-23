package queuedash

import "testing"

func TestSkipReachOf(t *testing.T) {
	remote := func(live bool) *Where {
		return &Where{Location: LocationRemote, Label: "Tower", MacChecks: []string{"Convex validation"}, LiveSkips: live}
	}
	run := func(repo string, where *Where, steps ...string) Run {
		var started []stateStep
		for _, name := range steps {
			started = append(started, stateStep{name: name, result: StepRunning, start: qdI64(1)})
		}
		return ResolveWhere(stateRun("r", StateRunning, func(r *Run) { r.RepoKey, r.Where = repo, where }, started))
	}
	passes := run("app", remote(true), "Convex validation", "Tests web")
	never := run("app", remote(false), "Convex validation", "Tests web")
	stoppedEarly := run("app", remote(false), "Convex validation")
	local := run("app", nil, "Tests web")
	otherRepo := run("other", remote(false), "Tests web")

	tests := []struct {
		name    string
		run     Run
		history []Run
		want    SkipReach
	}{
		{"checks on this machine", local, nil, SkipReachNow},
		{"a worker that has the control file", passes, nil, SkipReachNow},
		{"a worker that has not started", stoppedEarly, []Run{passes}, SkipReachStarting},
		{"before any step at all", run("app", remote(false)), []Run{passes}, SkipReachStarting},
		{"nothing known of the repository yet", stoppedEarly, nil, SkipReachStarting},
		{"a worker that started without the control file", never, []Run{passes}, SkipReachNever},
		{"a repository whose hook passes no skips", stoppedEarly, []Run{never}, SkipReachNever},
		{"only the newest run that reached a worker counts", stoppedEarly, []Run{stoppedEarly, local, passes, never}, SkipReachStarting},
		{"another repository's hook says nothing", stoppedEarly, []Run{otherRepo}, SkipReachStarting},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := skipReachOf(tt.run, tt.history); got != tt.want {
				t.Errorf("skipReachOf = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestRunningViewSaysWhetherASkipReachesIt(t *testing.T) {
	waiting := stateRun("now", StateRunning, func(r *Run) {
		r.RepoKey, r.SlotAcquiredAt = "app", qdI64(1)
		r.Where = &Where{Location: LocationRemote, Label: "Tower", MacChecks: []string{"Formatting"}}
	}, nil)
	state := BuildDashboardState(StateInput{NowMs: stateNowMs, Runs: []Run{waiting}})
	if len(state.Running) != 1 || state.Running[0].SkipReach != SkipReachStarting {
		t.Errorf("Running = %+v, want one a skip reaches once its worker starts", state.Running)
	}
}
