package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"regexp"
	"sync"
	"time"
)

// workerLoss is how a commit lost the worker its checks were sent to.
type workerLoss int

const (
	workerKept workerLoss = iota
	// lostBeforeChecks: no check had started there, so the run can go back in
	// line and nothing is lost.
	lostBeforeChecks
	// lostDuringChecks: the checks there cannot finish.
	lostDuringChecks
)

// The lines that tell of it in a run's log. The first is `worker pick --only`'s.
// The others are a hook's own: "<who>: could not push the snapshot to <host>"
// and "<who>: lost the ssh connection to <host>". A runner script says that it
// got going with "[<who>] slot <n> …", as the worker library does.
var (
	workerNotReachedLine = regexp.MustCompile(`(?m)^(?:commit-queue: worker \S+ is unreachable: |[\w-]+: could not push the snapshot to )`)
	connectionLostLine   = regexp.MustCompile(`(?m)^[\w-]+: lost the ssh connection to `)
	workerStartedLine    = regexp.MustCompile(`(?m)^\[[\w-]+\] slot \d+\b`)
)

// lossIn reads a commit's output for a lost worker.
func lossIn(output []byte) workerLoss {
	started := workerStartedLine.Match(output)
	switch {
	case connectionLostLine.Match(output) && started:
		return lostDuringChecks
	case !started && (workerNotReachedLine.Match(output) || connectionLostLine.Match(output)):
		return lostBeforeChecks
	}
	return workerKept
}

// maxDrops is how often a run goes back in line because its worker dropped out
// after it had answered. Past it the commit fails: something else is wrong.
const maxDrops = 3

// lossPoll is how often a running commit's output is read for a lost worker.
var lossPoll = time.Second

// lossWatch follows a commit's part of the run log.
type lossWatch struct {
	path string
	from int64
	stop func()
	done sync.WaitGroup
}

// watchForLoss calls onLost once the checks of the commit that log is about to
// record have lost their worker. A nil watch, when log is not a file, sees
// nothing.
func watchForLoss(ctx context.Context, log io.Writer, onLost func()) *lossWatch {
	file, ok := log.(*os.File)
	if !ok {
		return nil
	}
	info, err := file.Stat()
	if err != nil {
		return nil
	}
	ctx, stop := context.WithCancel(ctx)
	w := &lossWatch{path: file.Name(), from: info.Size(), stop: stop}
	w.done.Add(1)
	go func() {
		defer w.done.Done()
		ticker := time.NewTicker(lossPoll)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if w.loss() == lostDuringChecks {
					onLost()
					return
				}
			}
		}
	}()
	return w
}

// loss reads what the commit has written so far.
func (w *lossWatch) loss() workerLoss {
	file, err := os.Open(w.path)
	if err != nil {
		return workerKept
	}
	defer func() { _ = file.Close() }()
	output, err := io.ReadAll(io.NewSectionReader(file, w.from, 1<<62))
	if err != nil {
		return workerKept
	}
	// A line still being written is not read yet.
	return lossIn(output[:bytes.LastIndexByte(output, '\n')+1])
}

// end stops watching and returns what became of the worker.
func (w *lossWatch) end() workerLoss {
	if w == nil {
		return workerKept
	}
	w.stop()
	w.done.Wait()
	return w.loss()
}
