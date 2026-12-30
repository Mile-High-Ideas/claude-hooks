package cloudinbox

import (
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/milehighideas/claude-hooks/internal/queuedash"
)

// RunsPath is where the inbox takes reports.
const RunsPath = "/runs"

// maxReport bounds a report, both as sent and unpacked.
const maxReport = 4 << 20

// Server takes reports from cloud sessions into store. It has no way to read
// them back.
type Server struct {
	store *Store
	from  []netip.Addr
}

// NewServer takes reports from this machine and from the addresses in from.
// Whoever a caller is, is for the proxy at those addresses to check.
func NewServer(store *Store, from []netip.Addr) *Server {
	return &Server{store: store, from: from}
}

// ParseFrom reads a comma-separated list of addresses.
func ParseFrom(list string) ([]netip.Addr, error) {
	var out []netip.Addr
	for _, item := range strings.Split(list, ",") {
		if item = strings.TrimSpace(item); item == "" {
			continue
		}
		addr, err := netip.ParseAddr(item)
		if err != nil {
			return nil, fmt.Errorf("%q is not an IP address", item)
		}
		out = append(out, addr.Unmap())
	}
	return out, nil
}

func (s *Server) allows(remote string) bool {
	host, _, err := net.SplitHostPort(remote)
	if err != nil {
		return false
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	if addr.IsLoopback() {
		return true
	}
	for _, ok := range s.from {
		if ok == addr {
			return true
		}
	}
	return false
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case !s.allows(r.RemoteAddr):
		http.Error(w, "this address may not report here", http.StatusForbidden)
	case r.URL.Path != RunsPath:
		http.NotFound(w, r)
	case r.Method != http.MethodPost:
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "reports are sent with POST", http.StatusMethodNotAllowed)
	default:
		s.take(w, r)
	}
}

func (s *Server) take(w http.ResponseWriter, r *http.Request) {
	report, err := readReport(http.MaxBytesReader(w, r.Body, maxReport), r.Header.Get("Content-Encoding"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	switch err := s.store.Put(report, time.Now()); {
	case errors.Is(err, ErrBadReport):
		http.Error(w, err.Error(), http.StatusBadRequest)
	case err != nil:
		http.Error(w, "could not store the report", http.StatusInternalServerError)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func readReport(body io.Reader, encoding string) (queuedash.CloudReport, error) {
	var report queuedash.CloudReport
	if encoding == "gzip" {
		unpacked, err := gzip.NewReader(body)
		if err != nil {
			return report, fmt.Errorf("read report: %w", err)
		}
		body = unpacked
	}
	data, err := io.ReadAll(io.LimitReader(body, maxReport+1))
	if err != nil {
		return report, fmt.Errorf("read report: %w", err)
	}
	if len(data) > maxReport {
		return report, errors.New("the report is too large")
	}
	if err := json.Unmarshal(data, &report); err != nil {
		return report, fmt.Errorf("read report: %w", err)
	}
	return report, nil
}
