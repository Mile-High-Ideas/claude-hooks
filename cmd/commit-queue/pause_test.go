package main

import (
	"bytes"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/milehighideas/claude-hooks/internal/commitqueue"
)

func TestPauseAndResumeARunningRun(t *testing.T) {
	isolate(t)
	chdir(t, newRepo(t))
	var out, errOut bytes.Buffer
	if code := dispatch([]string{"acquire", "running", "--pid", strconv.Itoa(os.Getpid())}, &out, &errOut); code != 0 {
		t.Fatalf("acquire exited %d: %s", code, errOut.String())
	}
	q, _, repo, err := openQueue(".", 0)
	if err != nil {
		t.Fatal(err)
	}
	ref := commitqueue.RunRef{Name: "running", Repo: repo.CommonDir}

	if code := dispatch([]string{"pause", "running"}, &out, &errOut); code != 0 {
		t.Fatalf("pause exited %d: %s", code, errOut.String())
	}
	if ctl, _ := q.ReadControl(ref); !ctl.Paused() {
		t.Errorf("control %+v, want paused", ctl)
	}
	if !strings.Contains(out.String(), "keeps its slot") {
		t.Errorf("pause output %q", out.String())
	}

	if code := dispatch([]string{"resume", "running"}, &out, &errOut); code != 0 {
		t.Fatalf("resume exited %d: %s", code, errOut.String())
	}
	if ctl, _ := q.ReadControl(ref); ctl.Paused() {
		t.Errorf("control %+v, want resumed", ctl)
	}
}

func TestPauseRefusesAWaitingOrMissingRun(t *testing.T) {
	isolate(t)
	chdir(t, newRepo(t))
	queueTickets(t, "waiting")
	var out, errOut bytes.Buffer
	if code := dispatch([]string{"pause", "waiting"}, &out, &errOut); code != 1 {
		t.Errorf("pausing a waiting run: exit %d, want 1", code)
	}
	if !strings.Contains(errOut.String(), "move it instead") {
		t.Errorf("error %q should say what to do instead", errOut.String())
	}
	if code := dispatch([]string{"resume", "missing"}, &out, &errOut); code != 1 {
		t.Errorf("resuming a run not in the queue: exit %d, want 1", code)
	}
	if code := dispatch([]string{"pause"}, &out, &errOut); code != 2 {
		t.Errorf("pause without a name: exit %d, want 2", code)
	}
}
