package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
)

// E2EStatusContextPrefix starts the context of every commit status
// --publish-e2e-passes posts: "local-e2e/portal" for the portal suite. A CI
// workflow reads it to skip a suite that already passed on the same content.
const E2EStatusContextPrefix = "local-e2e/"

// e2eTempRefPrefix names the ref that briefly holds a commit on the remote
// so GitHub accepts a status for it before the branch itself is pushed.
const e2eTempRefPrefix = "refs/local-e2e/"

// zeroSHA is the object name git's pre-push hook gives a deleted ref.
const zeroSHA = "0000000000000000000000000000000000000000"

// pushedCommit is one line of the pre-push hook's input that updates a branch.
type pushedCommit struct {
	SHA       string
	RemoteRef string
}

// parsePrePushInput reads the pre-push hook's stdin ("<local ref> <local
// sha> <remote ref> <remote sha>" per line) and returns the commits pushed to
// branches. Deletions and tags are left out.
func parsePrePushInput(r io.Reader) ([]pushedCommit, error) {
	var commits []pushedCommit
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) != 4 {
			continue
		}
		sha, remoteRef := fields[1], fields[2]
		if sha == zeroSHA || !strings.HasPrefix(remoteRef, "refs/heads/") {
			continue
		}
		commits = append(commits, pushedCommit{SHA: sha, RemoteRef: remoteRef})
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read pre-push input: %w", err)
	}
	return commits, nil
}

var githubRemotePattern = regexp.MustCompile(`github\.com[:/]([^/]+)/([^/]+?)(?:\.git)?/?$`)

// githubRepo returns "owner/name" for a GitHub remote URL (https, ssh or
// scp-style), or "" for any other host.
func githubRepo(url string) string {
	match := githubRemotePattern.FindStringSubmatch(strings.TrimSpace(url))
	if match == nil {
		return ""
	}
	return match[1] + "/" + match[2]
}

// passPublisher posts a commit status for each recorded pass. Its funcs are
// the outside world: git and the GitHub API, replaced in tests.
type passPublisher struct {
	out io.Writer
	// postStatus posts a success status with context and description on sha
	// in repo ("owner/name").
	postStatus func(repo, sha, context, description string) error
	// git runs a git command in the repository.
	git func(args ...string) error
}

// newPassPublisher posts through the gh CLI and runs the real git.
func newPassPublisher(out io.Writer) passPublisher {
	return passPublisher{
		out: out,
		postStatus: func(repo, sha, context, description string) error {
			cmd := exec.Command("gh", "api", "--method", "POST", "repos/"+repo+"/statuses/"+sha,
				"-f", "state=success", "-f", "context="+context, "-f", "description="+description)
			if output, err := cmd.CombinedOutput(); err != nil {
				return fmt.Errorf("gh api statuses/%s: %w: %s", sha, err, strings.TrimSpace(string(output)))
			}
			return nil
		},
		git: func(args ...string) error {
			cmd := exec.Command("git", args...)
			if output, err := cmd.CombinedOutput(); err != nil {
				return fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(output)))
			}
			return nil
		},
	}
}

// passedSuites returns the suites with a recorded pass on the content of
// commit sha, in config order.
func passedSuites(sha string, config E2EConfig) ([]E2ESuite, error) {
	tree, err := gitOutputString("rev-parse", "--verify", sha+"^{tree}")
	if err != nil {
		return nil, err
	}
	store := e2ePassStore(config)
	var passed []E2ESuite
	for _, suite := range config.Suites {
		key, err := e2ePassKey(suite, tree)
		if err != nil {
			return nil, err
		}
		if passedBefore(store, key) {
			passed = append(passed, suite)
		}
	}
	return passed, nil
}

func gitOutputString(args ...string) (string, error) {
	output, err := exec.Command("git", args...).Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return strings.TrimSpace(string(output)), nil
}

// publish posts a status for each suite in suites on sha. GitHub refuses a
// status for a commit it has not got, and pre-push runs before the push, so
// when the first post fails it pushes sha to a temporary ref, posts, and
// deletes the ref. The status is then in place before the branch moves and
// a pull request workflow starts.
func (p passPublisher) publish(remote, repo, sha string, suites []E2ESuite) error {
	if len(suites) == 0 {
		return nil
	}
	err := p.postAll(repo, sha, suites)
	if err == nil {
		return nil
	}
	tempRef := e2eTempRefPrefix + sha
	if pushErr := p.git("push", "--no-verify", "--quiet", remote, sha+":"+tempRef); pushErr != nil {
		return fmt.Errorf("%w; pushing it to %s also failed: %w", err, tempRef, pushErr)
	}
	err = p.postAll(repo, sha, suites)
	if deleteErr := p.git("push", "--no-verify", "--quiet", remote, ":"+tempRef); deleteErr != nil {
		_, _ = fmt.Fprintf(p.out, "pre-push: could not delete %s on %s: %v\n", tempRef, remote, deleteErr)
	}
	return err
}

func (p passPublisher) postAll(repo, sha string, suites []E2ESuite) error {
	for _, suite := range suites {
		context := E2EStatusContextPrefix + suite.Name
		description := "Passed on this machine on the same content"
		if err := p.postStatus(repo, sha, context, description); err != nil {
			return err
		}
	}
	return nil
}

// publishE2EPasses is the pre-push hook's work: for each commit pushed to a
// branch of a GitHub remote, it posts a "local-e2e/<suite>" success status
// for every suite (limited by --e2e-suites) with a recorded pass on that
// commit's content. It never fails the push: problems are printed and
// skipped. CI and cloud sessions (CI, CLAUDE_CODE_REMOTE) publish nothing,
// so their pushes always get the CI run.
func publishE2EPasses(out io.Writer, remote, remoteURL string, input io.Reader, config E2EConfig, publisher passPublisher) {
	if os.Getenv("CI") != "" || os.Getenv("CLAUDE_CODE_REMOTE") != "" {
		return
	}
	repo := githubRepo(remoteURL)
	if repo == "" {
		return
	}
	suites, err := onlyNamedSuites(config.Suites, config.Only)
	if err != nil {
		_, _ = fmt.Fprintf(out, "pre-push: %v\n", err)
		return
	}
	config.Suites = suites
	commits, err := parsePrePushInput(input)
	if err != nil {
		_, _ = fmt.Fprintf(out, "pre-push: %v\n", err)
		return
	}
	for _, commit := range commits {
		passed, err := passedSuites(commit.SHA, config)
		if err != nil {
			_, _ = fmt.Fprintf(out, "pre-push: %v\n", err)
			continue
		}
		if err := publisher.publish(remote, repo, commit.SHA, passed); err != nil {
			_, _ = fmt.Fprintf(out, "pre-push: could not post local end-to-end passes for %s: %v\n", shortSHA(commit.SHA), err)
			continue
		}
		for _, suite := range passed {
			_, _ = fmt.Fprintf(out, "pre-push: %s%s passed locally on %s\n", E2EStatusContextPrefix, suite.Name, shortSHA(commit.SHA))
		}
	}
}

func shortSHA(sha string) string {
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}
