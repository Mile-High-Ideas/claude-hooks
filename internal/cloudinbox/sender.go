package cloudinbox

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/milehighideas/claude-hooks/internal/queuedash"
)

// sendTimeout is how long one report may take.
const sendTimeout = 10 * time.Second

// Sender posts reports to the inbox at an address.
type Sender struct {
	url    string
	client *http.Client
}

// NewSender sends to the inbox at base, such as https://inbox.example.com. A
// redirect is an answer from a sign-in page in front of the inbox, not from it,
// so it is not followed.
func NewSender(base string) *Sender {
	return &Sender{
		url: strings.TrimRight(base, "/") + RunsPath,
		client: &http.Client{
			Timeout:       sendTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// Send posts one report.
func (s *Sender) Send(ctx context.Context, report queuedash.CloudReport) error {
	data, err := json.Marshal(report)
	if err != nil {
		return fmt.Errorf("encode report: %w", err)
	}
	var body bytes.Buffer
	zip := gzip.NewWriter(&body)
	if _, err := zip.Write(data); err != nil {
		return fmt.Errorf("pack report: %w", err)
	}
	if err := zip.Close(); err != nil {
		return fmt.Errorf("pack report: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.url, &body)
	if err != nil {
		return fmt.Errorf("inbox address: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Content-Encoding", "gzip")
	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("reach the inbox: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusNoContent {
		said, _ := io.ReadAll(io.LimitReader(resp.Body, 200))
		return fmt.Errorf("the inbox answered %s: %s", resp.Status, strings.Join(strings.Fields(string(said)), " "))
	}
	return nil
}
