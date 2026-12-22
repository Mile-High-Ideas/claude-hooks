package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/milehighideas/claude-hooks/internal/buildinfo"
	"github.com/milehighideas/claude-hooks/internal/commitqueue"
)

func TestVersionCommandAndFlagAgree(t *testing.T) {
	want := "commit-queue " + buildinfo.Version() + "\n"
	for _, args := range [][]string{{"version"}, {"--version"}} {
		var out, errOut bytes.Buffer
		if code := dispatch(args, &out, &errOut); code != 0 || out.String() != want {
			t.Errorf("%v = %d %q (stderr %q), want 0 %q", args, code, out.String(), errOut.String(), want)
		}
	}
}

func TestStatusSaysTheVersion(t *testing.T) {
	report := buildStatusReport("/state", commitqueue.Snapshot{Slots: 2}, noWhere)
	var text, encoded bytes.Buffer
	writeStatusText(&text, report, time.Now())
	lines := strings.Split(strings.TrimSpace(text.String()), "\n")
	if !strings.HasPrefix(lines[0], "0 of 2 slots held") || lines[len(lines)-1] != "commit-queue "+buildinfo.Version() {
		t.Errorf("status should keep its first line and end with the version:\n%s", text.String())
	}
	if err := writeStatusJSON(&encoded, report); err != nil {
		t.Fatal(err)
	}
	var decoded struct{ Version string }
	if err := json.Unmarshal(encoded.Bytes(), &decoded); err != nil || decoded.Version != buildinfo.Version() {
		t.Errorf("status --json version = %q, %v", decoded.Version, err)
	}
}

func TestInstalledVersionFollowsTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "commit-queue")
	install := func(content string, age time.Duration) {
		t.Helper()
		writeFile(t, path, content)
		at := time.Now().Add(-age)
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	install("v0.20261222.9", 3*time.Hour)
	w := watchInstalledVersion(path, "v0.20261222.3")
	w.read = func(path string) (string, error) {
		content := readFile(t, path)
		if content == "half" {
			return "", errors.New("not a binary")
		}
		return content, nil
	}
	if got := w.current(); got != "v0.20261222.3" {
		t.Errorf("unchanged file = %q, want the running version without reading the file", got)
	}
	install("v0.20261222.4", 2*time.Hour)
	if got := w.current(); got != "v0.20261222.4" {
		t.Errorf("replaced file = %q, want v0.20261222.4", got)
	}
	install("half", time.Hour)
	if got := w.current(); got != "v0.20261222.4" {
		t.Errorf("half-copied file = %q, want the last version known", got)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if got := w.current(); got != "v0.20261222.4" {
		t.Errorf("missing file = %q, want the last version known", got)
	}
}
