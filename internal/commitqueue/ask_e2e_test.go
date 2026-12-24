package commitqueue

import (
	"errors"
	"strings"
	"testing"
)

func TestAskE2E(t *testing.T) {
	q, _, _ := newTestQueue(t, 1)
	mustAcquire(t, q, caller("one", 100))
	ref := RunRef{Name: "one", Repo: "/repo"}
	expect := func(asked, skipped string) {
		t.Helper()
		ctl, err := q.ReadControl(ref)
		if err != nil || strings.Join(ctl.WithE2E, ",") != asked || strings.Join(ctl.Skip, ",") != skipped {
			t.Errorf("asked %v, skipped %v (%v); want %q and %q", ctl.WithE2E, ctl.Skip, err, asked, skipped)
		}
	}
	if err := q.Skip(ref, "Lint", EndToEndStep+" phone"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := q.AskE2E(ref, "phone", "web"); err != nil {
			t.Fatal(err)
		}
	}
	expect("phone,web", "Lint")
	if err := q.UnaskE2E(ref, "phone"); err != nil {
		t.Fatal(err)
	}
	expect("web", "Lint")

	if err := q.Skip(ref, EndToEndStep); err != nil {
		t.Fatal(err)
	}
	if err := q.AskE2E(ref, "phone"); !errors.Is(err, ErrE2ESkipped) {
		t.Errorf("asked a run whose e2e is skipped: %v", err)
	}
	expect("web", "Lint,"+EndToEndStep)
	if err := q.AskE2E(RunRef{Name: "gone", Repo: "/repo"}, "phone"); !errors.Is(err, ErrNotQueued) {
		t.Errorf("asked a run that is not queued: %v", err)
	}
}
