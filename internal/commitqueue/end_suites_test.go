package commitqueue

import "testing"

func TestEndSuitesKeepsWhatElseWasAsked(t *testing.T) {
	q, err := New(Options{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	ref := RunRef{Name: "issue-1", Repo: "/repo/.git"}
	if err := q.UpdateControl(ref, func(ctl *RunControl) { ctl.Skip = []string{"Lint"} }); err != nil {
		t.Fatal(err)
	}
	for _, reason := range []string{"Typecheck failed", "Tests failed"} {
		if err := EndSuites(q.ControlPath(ref), reason); err != nil {
			t.Fatal(err)
		}
	}
	ctl, err := q.ReadControl(ref)
	if err != nil {
		t.Fatal(err)
	}
	if ctl.EndSuites != "Typecheck failed" || len(ctl.Skip) != 1 {
		t.Errorf("control = %+v, want the first reason and the skip", ctl)
	}

	// A run that goes back in line starts over: its next attempt runs the suites.
	if _, err := q.TakeRequeue(ref); err != nil {
		t.Fatal(err)
	}
	if ctl, _ = q.ReadControl(ref); ctl.EndSuites != "" || len(ctl.Skip) != 1 {
		t.Errorf("after a requeue control = %+v, want no early end and the skip", ctl)
	}
}
