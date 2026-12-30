package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/milehighideas/claude-hooks/internal/cloudinbox"
	"github.com/milehighideas/claude-hooks/internal/workerpool"
)

const defaultInboxPort = 4181

const inboxUsage = `usage:
  commit-queue inbox serve [--host 127.0.0.1] [--port 4181] [--from <ip>[,<ip>]] [--dir <folder>]
      take the reports of cloud sessions; --from lists the addresses, besides
      this machine, that may send them, and is needed for another --host
  commit-queue inbox follow [--dir <folder>]
      print the runs, and each new report, as JSON lines; the dashboard runs this over ssh
`

func defaultInboxDir() string {
	state := os.Getenv("XDG_STATE_HOME")
	if state == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			home = "."
		}
		state = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(state, "claude-hooks", "cloud-inbox")
}

// inboxOptions are the inbox command's flags.
type inboxOptions struct {
	host string
	port int
	from []netip.Addr
	dir  string
}

func parseInboxFlags(args []string, errOut io.Writer) (inboxOptions, error) {
	fs := flag.NewFlagSet("inbox", flag.ContinueOnError)
	fs.SetOutput(errOut)
	fs.Usage = func() { say(errOut, "%s", inboxUsage) }
	var o inboxOptions
	fs.StringVar(&o.host, "host", "127.0.0.1", "address to listen on")
	fs.IntVar(&o.port, "port", defaultInboxPort, "port to listen on")
	from := fs.String("from", "", "addresses that may send reports, besides this machine")
	fs.StringVar(&o.dir, "dir", defaultInboxDir(), "folder that holds the runs")
	if err := fs.Parse(args); err != nil {
		return o, err
	}
	var err error
	if o.from, err = cloudinbox.ParseFrom(*from); err != nil {
		say(errOut, "commit-queue inbox: --from: %v\n", err)
		return o, err
	}
	return o, nil
}

func isLoopback(host string) bool {
	addr, err := netip.ParseAddr(host)
	return host == "localhost" || (err == nil && addr.IsLoopback())
}

func runInbox(args []string, out, errOut io.Writer) int {
	if len(args) == 0 || (args[0] != "serve" && args[0] != "follow") {
		say(errOut, "%s", inboxUsage)
		return 2
	}
	o, err := parseInboxFlags(args[1:], errOut)
	if err != nil {
		return 2
	}
	if args[0] == "serve" && !isLoopback(o.host) && len(o.from) == 0 {
		say(errOut, "commit-queue inbox: --host %s needs --from, the address of the proxy that checks who sends\n", o.host)
		return 2
	}
	store, err := cloudinbox.OpenStore(o.dir)
	if err != nil {
		say(errOut, "%v\n", err)
		return 1
	}
	if args[0] == "follow" {
		if err := store.Stream(context.Background(), out); err != nil {
			say(errOut, "%v\n", err)
			return 1
		}
		return 0
	}
	addr := net.JoinHostPort(o.host, strconv.Itoa(o.port))
	say(out, "Cloud inbox on http://%s (runs: %s)\n", addr, o.dir)
	server := &http.Server{
		Addr: addr, Handler: cloudinbox.NewServer(store, o.from),
		ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second,
	}
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		say(errOut, "%v\n", err)
		return 1
	}
	return 0
}

// cloudInboxHost is the ssh host of the inbox in this machine's workers file,
// or "".
func cloudInboxHost() string {
	pool, err := workerpool.LoadPool(workerpool.DefaultPath())
	if err != nil {
		return ""
	}
	return pool.CloudInbox
}
