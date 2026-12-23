package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/milehighideas/claude-hooks/internal/commitqueue"
	"github.com/milehighideas/claude-hooks/internal/queuedash"
)

func TestCommitHeader(t *testing.T) {
	msgFile := filepath.Join(t.TempDir(), "msg.txt")
	writeFile(t, msgFile, "fix: from a file\n\nbody\n")
	tests := []struct {
		name   string
		args   []string
		want   string
		wantOK bool
	}{
		{"-m", []string{"-m", "feat: x\n\nbody"}, "feat: x", true},
		{"-mvalue", []string{"-mfeat: y"}, "feat: y", true},
		{"--message=", []string{"--message=feat: z"}, "feat: z", true},
		{"-F file", []string{"-q", "-F", msgFile}, "fix: from a file", true},
		{"--file=", []string{"--file=" + msgFile}, "fix: from a file", true},
		{"stdin is unknown", []string{"-F", "-"}, "", false},
		{"no message", []string{"--no-verify"}, "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := commitHeader(tt.args)
			if got != tt.want || ok != tt.wantOK {
				t.Errorf("commitHeader(%q) = %q, %v; want %q, %v", tt.args, got, ok, tt.want, tt.wantOK)
			}
		})
	}
}

func TestParseEnvLines(t *testing.T) {
	got, err := parseEnvLines("# pinned node\nPATH=/node/bin:/usr/bin\n\nTMPDIR=/repo/.git/tmp\n")
	if err != nil {
		t.Fatalf("parseEnvLines = %v", err)
	}
	want := []string{"PATH=/node/bin:/usr/bin", "TMPDIR=/repo/.git/tmp"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("parseEnvLines = %q, want %q", got, want)
	}
	for _, bad := range []string{"just words", "=value", "BAD KEY=1"} {
		if _, err := parseEnvLines(bad); err == nil {
			t.Errorf("parseEnvLines(%q) accepted", bad)
		}
	}
}

func TestValidName(t *testing.T) {
	for _, ok := range []string{"issue-12", "t1088.merge_2"} {
		if err := validName(ok); err != nil {
			t.Errorf("validName(%q) = %v", ok, err)
		}
	}
	for _, bad := range []string{"", ".hidden", "a/b", "a b"} {
		if validName(bad) == nil {
			t.Errorf("validName(%q) accepted", bad)
		}
	}
}

func TestWaitForNewExitsIgnoresOldOnes(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "old.exit")
	writeFile(t, old, "0\n")
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(old, past, past); err != nil {
		t.Fatalf("chtimes: %v", err)
	}
	since := time.Now().Add(-time.Minute)
	done := make(chan []finishedRun, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		runs, err := waitForNewExits(ctx, filepath.Join(dir, "*.exit"), since, time.Millisecond, func() {})
		if err != nil {
			t.Errorf("waitForNewExits = %v", err)
		}
		done <- runs
	}()
	if err := writeExit(filepath.Join(dir, "new.exit"), 1); err != nil {
		t.Fatalf("writeExit: %v", err)
	}
	runs := <-done
	if len(runs) != 1 || runs[0].Name != "new" || runs[0].Code != "1" {
		t.Errorf("runs = %+v, want only new: 1", runs)
	}
}

func TestStatusTextListsHoldersThenTheLineInOrder(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	snap := commitqueue.Snapshot{
		Slots: 2,
		Held:  []commitqueue.Slot{{Number: 1, Name: "issue-1", Repo: "/code/app/.git", StartedAt: now.Add(-90 * time.Second).UnixNano()}},
		Waiting: []commitqueue.Ticket{
			{Name: "issue-2", Repo: "/code/other/.git", QueuedAt: now.Add(-60 * time.Second).UnixNano()},
			{Name: "issue-3", Repo: "/code/app/.git", QueuedAt: now.Add(-5 * time.Second).UnixNano()},
		},
	}
	var out bytes.Buffer
	writeStatusText(&out, buildStatusReport("/state", snap, noWhere), now)
	text := out.String()
	for _, want := range []string{"1 of 2 slots held · 2 waiting", "slot-1  issue-1", "app", "1m30s", "#1     issue-2", "other", "#2     issue-3"} {
		if !strings.Contains(text, want) {
			t.Errorf("status lacks %q:\n%s", want, text)
		}
	}
	// The holder recorded nothing, so it runs here; the waiters have not
	// run yet, so they show no location.
	lines := strings.Split(strings.TrimSpace(text), "\n")
	if line := lineWith(lines, "issue-1"); !strings.HasSuffix(line, " [Local]") {
		t.Errorf("holder line %q does not end with [Local]", line)
	}
	for _, name := range []string{"issue-2", "issue-3"} {
		if line := lineWith(lines, name); strings.Contains(line, "[") {
			t.Errorf("waiter line %q shows a location although it has not run", line)
		}
	}
}

func noWhere(string, string) *queuedash.Where { return nil }

func TestStatusTextLabelsWhereEachRunRuns(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	snap := commitqueue.Snapshot{
		Slots: 2,
		Held: []commitqueue.Slot{
			{Number: 1, Name: "remote-run", Repo: "/code/app/.git", StartedAt: now.UnixNano()},
			{Number: 2, Name: "local-run", Repo: "/code/app/.git", StartedAt: now.UnixNano()},
			{Number: 3, Name: "unrecorded-run", Repo: "/code/app/.git", StartedAt: now.UnixNano()},
		},
		Waiting: []commitqueue.Ticket{
			{Name: "unknown-run", Repo: "/code/app/.git", QueuedAt: now.UnixNano()},
			{Name: "requeued-run", Repo: "/code/app/.git", QueuedAt: now.UnixNano()},
		},
	}
	known := map[string]*queuedash.Where{
		"remote-run":   {Location: "remote", Runner: "tower-ci", Label: "Tower"},
		"local-run":    {Location: "local", Label: "Local"},
		"requeued-run": {Location: "remote", Runner: "tower-ci", Label: "Tower"},
	}
	var out bytes.Buffer
	writeStatusText(&out, buildStatusReport("/state", snap, knownWhere(known)), now)
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	tests := []struct {
		run  string
		want string
	}{
		{"remote-run", " [Tower]"},
		{"local-run", " [Local]"},
		{"unrecorded-run", " [Local]"},
		{"requeued-run", " [Tower]"},
		{"unknown-run", ""},
	}
	for _, tt := range tests {
		t.Run(tt.run, func(t *testing.T) {
			line := lineWith(lines, tt.run)
			if tt.want != "" && !strings.HasSuffix(line, tt.want) {
				t.Errorf("line %q does not end with %q", line, tt.want)
			}
			if tt.want == "" && strings.Contains(line, "[") {
				t.Errorf("line %q shows a location although none is known", line)
			}
		})
	}
}

func knownWhere(known map[string]*queuedash.Where) whereLookup {
	return func(name, _ string) *queuedash.Where { return known[name] }
}

func TestStatusJSONCarriesWhereEachRunRuns(t *testing.T) {
	snap := commitqueue.Snapshot{
		Slots: 2,
		Held: []commitqueue.Slot{
			{Number: 1, Name: "remote-run", Repo: "/code/app/.git"},
			{Number: 2, Name: "unrecorded-run", Repo: "/code/app/.git"},
		},
		Waiting: []commitqueue.Ticket{{ID: "t1", Name: "unknown-run", Repo: "/code/app/.git"}},
	}
	known := map[string]*queuedash.Where{
		"remote-run": {Location: "remote", Runner: "tower-ci", Label: "Tower", MacChecks: []string{"Changelog"}},
	}
	var out bytes.Buffer
	if err := writeStatusJSON(&out, buildStatusReport("/state", snap, knownWhere(known))); err != nil {
		t.Fatalf("writeStatusJSON = %v", err)
	}
	var got struct {
		Dir   string `json:"dir"`
		Slots int    `json:"slots"`
		Held  []struct {
			Slot  int              `json:"slot"`
			Name  string           `json:"name"`
			Where *queuedash.Where `json:"where"`
		} `json:"held"`
		Waiting []struct {
			ID    string           `json:"id"`
			Where *queuedash.Where `json:"where"`
		} `json:"waiting"`
	}
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("decode %s: %v", out.String(), err)
	}
	if got.Dir != "/state" || got.Slots != 2 || len(got.Held) != 2 || len(got.Waiting) != 1 {
		t.Fatalf("status JSON = %s", out.String())
	}
	tests := []struct {
		name  string
		where *queuedash.Where
		want  *queuedash.Where
	}{
		{"recorded holder", got.Held[0].Where, known["remote-run"]},
		{"unrecorded holder", got.Held[1].Where, queuedash.AssumedLocal()},
		{"waiter that has not run", got.Waiting[0].Where, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if !reflect.DeepEqual(tt.where, tt.want) {
				t.Errorf("where = %+v, want %+v", tt.where, tt.want)
			}
		})
	}
	if got.Held[0].Slot != 1 || got.Held[0].Name != "remote-run" || got.Waiting[0].ID != "t1" {
		t.Errorf("slot and ticket fields lost: %s", out.String())
	}
}

func lineWith(lines []string, name string) string {
	for _, l := range lines {
		if strings.Contains(l, name) {
			return l
		}
	}
	return ""
}

func TestWhereReaderReadsTheRunsWhereFile(t *testing.T) {
	q, err := commitqueue.New(commitqueue.Options{Dir: t.TempDir(), Slots: 1})
	if err != nil {
		t.Fatal(err)
	}
	repo := "/code/app/.git"
	dir := runsDir(q, repoInfo{Key: commitqueue.RepoKey(repo)})
	writeFile(t, queuedash.WhereFile(dir, "issue-1"), `{"location":"remote","runner":"tower-ci","label":"Tower","reason":"auto: probe ok"}`)
	writeFile(t, queuedash.WhereFile(dir, "issue-2"), `garbled`)
	read := whereReader(q)
	if got := whereTag(read("issue-1", repo)); got != " [Tower]" {
		t.Errorf("issue-1 tag = %q, want [Tower]", got)
	}
	for _, name := range []string{"issue-2", "issue-3"} {
		if got := read(name, repo); got != nil {
			t.Errorf("%s where = %+v, want nil", name, got)
		}
	}
}

func TestDispatchRejectsBadUsage(t *testing.T) {
	var out, errOut bytes.Buffer
	for _, args := range [][]string{{}, {"nope"}, {"run", "only-name"}, {"release"}} {
		if code := dispatch(args, &out, &errOut); code != 2 {
			t.Errorf("dispatch(%q) = %d, want 2", args, code)
		}
	}
}

func TestStatusTextSaysWhichE2EIsSkipped(t *testing.T) {
	report := buildStatusReport("/state", commitqueue.Snapshot{Slots: 1, Waiting: []commitqueue.Ticket{{Name: "issue-1"}, {Name: "issue-2"}}}, noWhere)
	report.Waiting[0].E2ESkip = &queuedash.E2ESkip{Text: "Android e2e skipped"}
	var out bytes.Buffer
	writeStatusText(&out, report, time.Now())
	lines := strings.Split(out.String(), "\n")
	if line := lineWith(lines, "issue-1"); !strings.HasSuffix(line, " · Android e2e skipped") {
		t.Errorf("line %q does not say what is skipped", line)
	}
	if line := lineWith(lines, "issue-2"); strings.Contains(line, "e2e") {
		t.Errorf("line %q speaks of e2e", line)
	}
}
