package cloudinbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/milehighideas/claude-hooks/internal/queuedash"
)

func ptr[T any](v T) *T { return &v }

func report(name string, state queuedash.RunState, sentAt int64) queuedash.CloudReport {
	return queuedash.CloudReport{
		Session: "cse_01Ab", SentAt: sentAt, Log: "log of " + name,
		Run: queuedash.RunningView{Run: queuedash.Run{
			Name: name, RepoKey: "app-1", Repo: "app", State: state,
			QueuedAt: ptr(int64(1000)), SlotAcquiredAt: ptr(int64(2000)),
		}},
	}
}

func openStore(t *testing.T) *Store {
	t.Helper()
	s, err := OpenStore(filepath.Join(t.TempDir(), "inbox"))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func stored(t *testing.T, s *Store) []Entry {
	t.Helper()
	files, err := s.files()
	if err != nil {
		t.Fatal(err)
	}
	var out []Entry
	for _, f := range files {
		e, err := readEntry(filepath.Join(s.dir, f.Name()))
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, e)
	}
	return out
}

func TestSendArrivesInTheStore(t *testing.T) {
	s := openStore(t)
	server := httptest.NewServer(NewServer(s, nil))
	defer server.Close()
	sender := NewSender(server.URL + "/")
	for i, state := range []queuedash.RunState{queuedash.StateWaiting, queuedash.StateRunning, queuedash.StateFinished} {
		if err := sender.Send(context.Background(), report("one", state, int64(i))); err != nil {
			t.Fatal(err)
		}
	}
	got := stored(t, s)
	if len(got) != 1 {
		t.Fatalf("stored %d runs, want the one run's last report", len(got))
	}
	if e := got[0]; e.Report.Run.State != queuedash.StateFinished || e.Report.Log != "log of one" || e.ReceivedAt == 0 {
		t.Errorf("stored %+v", e)
	}
}

func TestSendSaysWhatTheInboxAnswered(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/login", http.StatusFound)
	}))
	defer server.Close()
	err := NewSender(server.URL).Send(context.Background(), report("one", queuedash.StateRunning, 1))
	if err == nil || !strings.Contains(err.Error(), "302") {
		t.Errorf("err = %v, want the sign-in redirect reported", err)
	}
}

func TestServerRefuses(t *testing.T) {
	good, err := json.Marshal(report("one", queuedash.StateRunning, 1))
	if err != nil {
		t.Fatal(err)
	}
	noQueue := report("one", queuedash.StateRunning, 1)
	noQueue.Run.QueuedAt = nil
	unnamed, _ := json.Marshal(noQueue)
	from, err := ParseFrom("192.0.2.7, 2001:db8::1")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name, method, path, remote, body string
		want                             int
	}{
		{"takes this machine", "POST", RunsPath, "127.0.0.1:9", string(good), 204},
		{"takes a listed address", "POST", RunsPath, "192.0.2.7:9", string(good), 204},
		{"takes it as a mapped address", "POST", RunsPath, "[::ffff:192.0.2.7]:9", string(good), 204},
		{"another address", "POST", RunsPath, "192.0.2.8:9", string(good), 403},
		{"reading", "GET", RunsPath, "127.0.0.1:9", "", 405},
		{"another path", "POST", "/", "127.0.0.1:9", string(good), 404},
		{"what is not JSON", "POST", RunsPath, "127.0.0.1:9", "<html>", 400},
		{"a run without a queue time", "POST", RunsPath, "127.0.0.1:9", string(unnamed), 400},
		{"too much", "POST", RunsPath, "127.0.0.1:9", strings.Repeat(" ", maxReport+1), 400},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, tt.path, strings.NewReader(tt.body))
			req.RemoteAddr = tt.remote
			rec := httptest.NewRecorder()
			NewServer(openStore(t), from).ServeHTTP(rec, req)
			if rec.Code != tt.want {
				t.Errorf("status %d, want %d: %s", rec.Code, tt.want, rec.Body)
			}
		})
	}
	if _, err := ParseFrom("example.com"); err == nil {
		t.Error("ParseFrom took a host name")
	}
}

func TestPutDropsAnOvertakenReport(t *testing.T) {
	s := openStore(t)
	for _, r := range []queuedash.CloudReport{report("one", queuedash.StateFinished, 20), report("one", queuedash.StateRunning, 10)} {
		if err := s.Put(r, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if got := stored(t, s); len(got) != 1 || got[0].Report.Run.State != queuedash.StateFinished {
		t.Errorf("stored %+v, want the finished run kept", got)
	}
}

func TestPutPrunes(t *testing.T) {
	s := openStore(t)
	now := time.Now()
	for i := range keepRuns + 3 {
		if err := s.Put(report(fmt.Sprintf("run-%d", i), queuedash.StateFinished, 1), now); err != nil {
			t.Fatal(err)
		}
	}
	files, _ := s.files()
	if len(files) != keepRuns {
		t.Fatalf("kept %d runs, want %d", len(files), keepRuns)
	}
	old := now.Add(-keepFor - time.Hour)
	for _, f := range files {
		if err := os.Chtimes(filepath.Join(s.dir, f.Name()), old, old); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Put(report("new", queuedash.StateRunning, 1), now); err != nil {
		t.Fatal(err)
	}
	if got := stored(t, s); len(got) != 1 || got[0].Report.Run.Name != "new" {
		t.Errorf("kept %d runs, want only the new one", len(got))
	}
}

// streamed is an Open that reads a store without ssh.
func streamed(s *Store) Open {
	return func(ctx context.Context, _ string, read func(io.Reader) error) error {
		r, w := io.Pipe()
		go func() { _ = w.CloseWithError(s.Stream(ctx, w)) }()
		defer func() { _ = r.Close() }()
		return read(r)
	}
}

func TestFollowerFollowsTheStore(t *testing.T) {
	s := openStore(t)
	if err := s.Put(report("one", queuedash.StateRunning, 1), time.Now()); err != nil {
		t.Fatal(err)
	}
	f := NewFollower(func() string { return "tower" }, streamed(s))
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	go f.Run(ctx)
	waitFor := func(what string, ok func(*queuedash.CloudView) bool) {
		t.Helper()
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			if ok(f.View(time.Now())) {
				return
			}
		}
		t.Fatalf("the follower never showed %s: %+v", what, f.View(time.Now()))
	}
	waitFor("the run", func(v *queuedash.CloudView) bool {
		return len(v.Runs) == 1 && v.Runs[0].Run.State == queuedash.StateRunning
	})
	if err := s.Put(report("one", queuedash.StateFinished, 2), time.Now()); err != nil {
		t.Fatal(err)
	}
	waitFor("its result", func(v *queuedash.CloudView) bool { return v.Runs[0].Run.State == queuedash.StateFinished })
	run := f.View(time.Now()).Runs[0]
	if run.SessionURL != "https://claude.ai/code/session_01Ab" {
		t.Errorf("session URL %q", run.SessionURL)
	}
	if log, ok := f.Log(run.ID); !ok || log != "log of one" {
		t.Errorf("log %q, %v", log, ok)
	}
	if _, ok := f.Log("other"); ok {
		t.Error("found the log of an unknown run")
	}
}

func TestFollowerTellsALostRun(t *testing.T) {
	f := NewFollower(func() string { return "tower" }, nil)
	if v := NewFollower(func() string { return "" }, nil).View(time.Now()); v != nil {
		t.Errorf("without an inbox the view is %+v, want nil", v)
	}
	// The inbox's clock is a minute behind this machine's.
	const skew = 60_000
	inbox := int64(1_000_000)
	here := time.UnixMilli(inbox + skew)
	entry := func(name string, state queuedash.RunState, receivedAt int64) *Entry {
		return &Entry{ID: name, ReceivedAt: receivedAt, Report: report(name, state, 1)}
	}
	silent := inbox - lostAfter.Milliseconds() - 1
	f.apply(message{Now: inbox, Start: true}, here)
	f.apply(message{Now: inbox, Entry: entry("done", queuedash.StateFinished, silent)}, here)
	f.apply(message{Now: inbox, Entry: entry("silent", queuedash.StateRunning, silent)}, here)
	f.apply(message{Now: inbox, Entry: entry("live", queuedash.StateRunning, inbox)}, here)
	f.apply(message{Now: inbox, Entry: entry("old", queuedash.StateFinished, inbox-showFor.Milliseconds()-1)}, here)

	view := f.View(here)
	var order []string
	for _, r := range view.Runs {
		order = append(order, r.ID)
		if r.Lost != (r.ID == "silent") {
			t.Errorf("%s: lost = %v", r.ID, r.Lost)
		}
	}
	if got := strings.Join(order, " "); got != "live silent done" {
		t.Errorf("runs %q", got)
	}
	if at := view.Runs[1].AsOf; at != silent+skew {
		t.Errorf("the lost run is measured to %d, want its last report on this clock, %d", at, silent+skew)
	}
	if ms := view.Runs[0].Run.ElapsedMs; ms == nil || *ms != here.UnixMilli()-2000 {
		t.Errorf("the live run's elapsed time is %v", ms)
	}
}

func TestFollowerSaysWhyItCannotRead(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	f := NewFollower(func() string { return "tower" }, func(context.Context, string, func(io.Reader) error) error {
		stop()
		return errors.New("no route to host")
	})
	f.Run(ctx)
	if got := f.View(time.Now()).Problem; got != "Cannot read the cloud runs on tower: no route to host" {
		t.Errorf("problem %q", got)
	}
}
