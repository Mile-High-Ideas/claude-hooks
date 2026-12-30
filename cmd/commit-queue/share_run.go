package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/milehighideas/claude-hooks/internal/cloudinbox"
	"github.com/milehighideas/claude-hooks/internal/commitqueue"
	"github.com/milehighideas/claude-hooks/internal/queuedash"
)

// InboxEnv is the address of the inbox that a run reports to, so that a
// dashboard on another machine shows it. A cloud session's environment sets it.
const InboxEnv = "COMMIT_QUEUE_INBOX"

// sessionEnv is the cloud session's id, set by Claude Code.
const sessionEnv = "CLAUDE_CODE_REMOTE_SESSION_ID"

const (
	shareEvery = 3 * time.Second
	// shareSoon is how soon it looks again for a run whose log has not begun.
	shareSoon = 200 * time.Millisecond
	// shareLogBytes is how much of the log's end a report has.
	shareLogBytes = 64 << 10
	// lastShareTries is how often the run's result is sent before giving up.
	lastShareTries = 3
)

// sharedRun reports one run to the inbox while it goes on. A report that fails
// never changes the run: the log says so once.
type sharedRun struct {
	sender    *cloudinbox.Sender
	session   string
	collector *queuedash.Collector
	repoKey   string
	name      string
	logPath   string
	log       io.Writer
	failed    bool
	stop      context.CancelFunc
	stopped   chan struct{}
}

// shareRun starts reporting a run, or returns nil without InboxEnv.
func shareRun(q *commitqueue.Queue, repo repoInfo, name, logPath string, log io.Writer) *sharedRun {
	address := strings.TrimSpace(os.Getenv(InboxEnv))
	if address == "" {
		return nil
	}
	history, err := queuedash.OpenHistory(filepath.Join(q.Dir(), "history.jsonl"))
	if err != nil {
		say(log, "[run-commit] not shown on the shared dashboard: %v\n", err)
		return nil
	}
	session := os.Getenv(sessionEnv)
	if session == "" {
		session, _ = os.Hostname()
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &sharedRun{
		sender: cloudinbox.NewSender(address), session: session,
		collector: queuedash.NewCollector(q, history, nil),
		repoKey:   commitqueue.RepoKey(repo.CommonDir), name: name,
		logPath: logPath, log: log, stop: cancel, stopped: make(chan struct{}),
	}
	go s.loop(ctx)
	return s
}

func (s *sharedRun) loop(ctx context.Context) {
	defer close(s.stopped)
	for {
		wait := shareEvery
		sent, err := s.send(ctx)
		if !sent {
			wait = shareSoon
		}
		if err != nil && ctx.Err() == nil && !s.failed {
			s.failed = true
			say(s.log, "[run-commit] the shared dashboard does not get this run: %v\n", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// send reports the run as it is now. It returns false when there is nothing to
// report yet.
func (s *sharedRun) send(ctx context.Context) (bool, error) {
	now := time.Now()
	view, ok := s.collector.ReportOf(s.repoKey, s.name, now)
	if !ok {
		return false, nil
	}
	return true, s.sender.Send(ctx, queuedash.CloudReport{
		Session: s.session,
		SentAt:  now.UnixMilli(),
		Run:     queuedash.InCloud(view, s.session),
		Log:     logEnd(s.logPath, shareLogBytes),
	})
}

// quiet ends the reports while the run goes on. The exit file has to be newer
// than the log's last line, so it comes before that file is written.
func (s *sharedRun) quiet() {
	if s == nil {
		return
	}
	s.stop()
	<-s.stopped
}

// finish sends the run's result, once its exit file is written.
func (s *sharedRun) finish() {
	if s == nil {
		return
	}
	s.quiet()
	tries := lastShareTries
	if s.failed {
		tries = 1 // the inbox has not been there all along
	}
	for i := range tries {
		if i > 0 {
			time.Sleep(time.Second)
		}
		if _, err := s.send(context.Background()); err == nil {
			return
		}
	}
}

// logEnd is the last n bytes of the file at path, from the start of a line.
func logEnd(path string, n int64) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return ""
	}
	cut := info.Size() > n
	if cut {
		if _, err := f.Seek(-n, io.SeekEnd); err != nil {
			return ""
		}
	}
	data, err := io.ReadAll(io.LimitReader(f, n))
	if err != nil {
		return ""
	}
	text := string(data)
	if cut {
		if _, rest, ok := strings.Cut(text, "\n"); ok {
			text = rest
		}
	}
	return strings.ToValidUTF8(text, "\uFFFD")
}
