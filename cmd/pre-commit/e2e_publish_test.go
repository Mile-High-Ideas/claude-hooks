//go:build !windows

package main

import (
	"bytes"
	"errors"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestParsePrePushInput(t *testing.T) {
	sha := strings.Repeat("a", 40)
	tests := []struct {
		name  string
		input string
		want  []pushedCommit
	}{
		{"branch", "refs/heads/feat " + sha + " refs/heads/feat " + zeroSHA + "\n", []pushedCommit{{SHA: sha, RemoteRef: "refs/heads/feat"}}},
		{"deletion", "(delete) " + zeroSHA + " refs/heads/feat " + sha + "\n", nil},
		{"tag", "refs/tags/v1 " + sha + " refs/tags/v1 " + zeroSHA + "\n", nil},
		{"blank and malformed lines", "\nnot a push line\n", nil},
		{"two branches", "a " + sha + " refs/heads/a " + zeroSHA + "\nb " + sha + " refs/heads/b " + zeroSHA + "\n",
			[]pushedCommit{{SHA: sha, RemoteRef: "refs/heads/a"}, {SHA: sha, RemoteRef: "refs/heads/b"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parsePrePushInput(strings.NewReader(tt.input))
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestGithubRepo(t *testing.T) {
	tests := []struct{ url, want string }{
		{"https://github.com/Mile-High-Ideas/camconow-portal.git", "Mile-High-Ideas/camconow-portal"},
		{"https://github.com/Mile-High-Ideas/camconow-portal", "Mile-High-Ideas/camconow-portal"},
		{"git@github.com:Mile-High-Ideas/claude-hooks.git", "Mile-High-Ideas/claude-hooks"},
		{"ssh://git@github.com/Mile-High-Ideas/claude-hooks.git", "Mile-High-Ideas/claude-hooks"},
		{"https://gitlab.com/someone/repo.git", ""},
		{"/srv/git/repo.git", ""},
	}
	for _, tt := range tests {
		if got := githubRepo(tt.url); got != tt.want {
			t.Errorf("githubRepo(%q) = %q, want %q", tt.url, got, tt.want)
		}
	}
}

// fakePublisher records the statuses posted and the git commands run. The
// first failPosts posts fail, as GitHub does for a commit it has not got.
type fakePublisher struct {
	failPosts int
	posted    []string
	gitCalls  []string
}

func (f *fakePublisher) publisher(out *bytes.Buffer) passPublisher {
	return passPublisher{
		out: out,
		postStatus: func(repo, sha, context, _ string) error {
			if f.failPosts > 0 {
				f.failPosts--
				return errors.New("HTTP 422: No commit found for SHA")
			}
			f.posted = append(f.posted, repo+" "+shortSHA(sha)+" "+context)
			return nil
		},
		git: func(args ...string) error {
			f.gitCalls = append(f.gitCalls, strings.Join(args, " "))
			return nil
		},
	}
}

func TestPublishPostsDirectlyWhenGitHubHasTheCommit(t *testing.T) {
	fake := &fakePublisher{}
	suites := []E2ESuite{{Name: "portal"}}

	if err := fake.publisher(&bytes.Buffer{}).publish("origin", "o/r", strings.Repeat("b", 40), suites); err != nil {
		t.Fatal(err)
	}
	if len(fake.gitCalls) != 0 {
		t.Errorf("pushed a temporary ref without needing one: %v", fake.gitCalls)
	}
	if want := []string{"o/r bbbbbbbbbbbb local-e2e/portal"}; !slices.Equal(fake.posted, want) {
		t.Errorf("posted %v, want %v", fake.posted, want)
	}
}

func TestPublishPushesATemporaryRefForANewCommit(t *testing.T) {
	sha := strings.Repeat("c", 40)
	fake := &fakePublisher{failPosts: 1}
	suites := []E2ESuite{{Name: "portal"}, {Name: "mobile"}}

	if err := fake.publisher(&bytes.Buffer{}).publish("origin", "o/r", sha, suites); err != nil {
		t.Fatal(err)
	}
	wantGit := []string{
		"push --no-verify --quiet origin " + sha + ":refs/local-e2e/" + sha,
		"push --no-verify --quiet origin :refs/local-e2e/" + sha,
	}
	if !slices.Equal(fake.gitCalls, wantGit) {
		t.Errorf("git calls %v, want %v", fake.gitCalls, wantGit)
	}
	want := []string{"o/r cccccccccccc local-e2e/portal", "o/r cccccccccccc local-e2e/mobile"}
	if !slices.Equal(fake.posted, want) {
		t.Errorf("posted %v, want %v", fake.posted, want)
	}
}

func TestPublishReportsAPostThatStillFails(t *testing.T) {
	fake := &fakePublisher{failPosts: 2}

	err := fake.publisher(&bytes.Buffer{}).publish("origin", "o/r", strings.Repeat("d", 40), []E2ESuite{{Name: "portal"}})

	if err == nil {
		t.Fatal("expected an error when the status cannot be posted")
	}
	if len(fake.gitCalls) != 2 {
		t.Errorf("the temporary ref should be pushed and deleted, got %v", fake.gitCalls)
	}
}

// commitStaged commits the index in the working directory and returns the
// commit's hash.
func commitStaged(t *testing.T) string {
	t.Helper()
	cmd := exec.Command("git", "-c", "user.name=test", "-c", "user.email=test@example.com", "commit", "-q", "--no-verify", "-m", "test")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git commit: %v\n%s", err, out)
	}
	sha, err := gitOutputString("rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	return sha
}

func TestPublishE2EPassesPostsOnlySuitesThatPassedOnTheCommit(t *testing.T) {
	t.Setenv("CI", "")
	t.Setenv("CLAUDE_CODE_REMOTE", "")
	stage := newE2ERepo(t)
	stage("apps/web/a.ts", "one")
	stage("apps/api/b.ts", "one")
	config := E2EConfig{
		LockFile: filepath.Join(t.TempDir(), "e2e.lock"),
		Suites: []E2ESuite{
			{Name: "web", Paths: []string{"apps/web/"}, Command: "true"},
			{Name: "api", Paths: []string{"apps/api/"}, Command: "false"},
		},
	}
	// A real check records the web pass; the api suite fails.
	_ = checkE2E(&bytes.Buffer{}, []string{"apps/web/a.ts", "apps/api/b.ts"}, false, config)
	sha := commitStaged(t)
	input := "refs/heads/feat " + sha + " refs/heads/feat " + zeroSHA + "\n"

	fake := &fakePublisher{}
	publishE2EPasses(&bytes.Buffer{}, "origin", "git@github.com:o/r.git", strings.NewReader(input), config, fake.publisher(&bytes.Buffer{}))

	if want := []string{"o/r " + shortSHA(sha) + " local-e2e/web"}; !slices.Equal(fake.posted, want) {
		t.Errorf("posted %v, want %v", fake.posted, want)
	}

	// A later commit that changes the web suite's content has no pass.
	stage("apps/web/a.ts", "two")
	next := commitStaged(t)
	fake = &fakePublisher{}
	publishE2EPasses(&bytes.Buffer{}, "origin", "git@github.com:o/r.git",
		strings.NewReader("refs/heads/feat "+next+" refs/heads/feat "+sha+"\n"), config, fake.publisher(&bytes.Buffer{}))
	if len(fake.posted) != 0 {
		t.Errorf("posted %v for content that never passed", fake.posted)
	}
}

func TestPublishE2EPassesHonorsTheSuiteFilter(t *testing.T) {
	t.Setenv("CI", "")
	t.Setenv("CLAUDE_CODE_REMOTE", "")
	stage := newE2ERepo(t)
	stage("apps/web/a.ts", "one")
	config := E2EConfig{
		LockFile: filepath.Join(t.TempDir(), "e2e.lock"),
		Suites: []E2ESuite{
			{Name: "web", Paths: []string{"apps/web/"}, Command: "true"},
			{Name: "web-android", Paths: []string{"apps/web/"}, Command: "true"},
		},
	}
	_ = checkE2E(&bytes.Buffer{}, []string{"apps/web/a.ts"}, false, config)
	sha := commitStaged(t)

	fake := &fakePublisher{}
	publishE2EPasses(&bytes.Buffer{}, "origin", "https://github.com/o/r", strings.NewReader("refs/heads/feat "+sha+" refs/heads/feat "+zeroSHA+"\n"),
		withNamedSuites(config, "web-android"), fake.publisher(&bytes.Buffer{}))

	if want := []string{"o/r " + shortSHA(sha) + " local-e2e/web-android"}; !slices.Equal(fake.posted, want) {
		t.Errorf("posted %v, want %v", fake.posted, want)
	}
}

func TestPublishE2EPassesSkipsCIAndCloudSessions(t *testing.T) {
	stage := newE2ERepo(t)
	stage("apps/web/a.ts", "one")
	config := E2EConfig{
		LockFile: filepath.Join(t.TempDir(), "e2e.lock"),
		Suites:   []E2ESuite{{Name: "web", Paths: []string{"apps/web/"}, Command: "true"}},
	}
	_ = checkE2E(&bytes.Buffer{}, []string{"apps/web/a.ts"}, false, config)
	sha := commitStaged(t)
	input := "refs/heads/feat " + sha + " refs/heads/feat " + zeroSHA + "\n"

	for _, env := range []string{"CI", "CLAUDE_CODE_REMOTE"} {
		t.Run(env, func(t *testing.T) {
			t.Setenv("CI", "")
			t.Setenv("CLAUDE_CODE_REMOTE", "")
			t.Setenv(env, "true")
			fake := &fakePublisher{}
			publishE2EPasses(&bytes.Buffer{}, "origin", "https://github.com/o/r", strings.NewReader(input), config, fake.publisher(&bytes.Buffer{}))
			if len(fake.posted) != 0 {
				t.Errorf("posted %v with %s set", fake.posted, env)
			}
		})
	}
}

func TestPublishE2EPassesIgnoresNonGitHubRemotes(t *testing.T) {
	t.Setenv("CI", "")
	t.Setenv("CLAUDE_CODE_REMOTE", "")
	fake := &fakePublisher{}
	input := "refs/heads/feat " + strings.Repeat("e", 40) + " refs/heads/feat " + zeroSHA + "\n"

	publishE2EPasses(&bytes.Buffer{}, "origin", "https://gitlab.com/o/r.git", strings.NewReader(input),
		E2EConfig{Suites: []E2ESuite{{Name: "web"}}}, fake.publisher(&bytes.Buffer{}))

	if len(fake.posted) != 0 || len(fake.gitCalls) != 0 {
		t.Errorf("acted on a non-GitHub remote: posted %v, git %v", fake.posted, fake.gitCalls)
	}
}

func TestCheckE2ERecordsPassesWithoutCaching(t *testing.T) {
	stage := newE2ERepo(t)
	stage("apps/web/a.ts", "one")
	config := E2EConfig{
		LockFile: filepath.Join(t.TempDir(), "e2e.lock"),
		Suites:   []E2ESuite{{Name: "web", Paths: []string{"apps/web/"}, Command: "true"}},
	}

	if err := checkE2E(&bytes.Buffer{}, []string{"apps/web/a.ts"}, false, config); err != nil {
		t.Fatal(err)
	}
	tree, err := stagedTree()
	if err != nil {
		t.Fatal(err)
	}
	key, err := e2ePassKey(config.Suites[0], tree)
	if err != nil {
		t.Fatal(err)
	}
	if !passedBefore(e2ePassStore(config), key) {
		t.Error("a passing suite should be recorded even with cachePasses off")
	}
}
