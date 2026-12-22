// Package scripts tests the release scripts against throwaway repositories.
package scripts

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// repo is a clone of a bare origin, set up like this repository on main with
// one release behind it.
type repo struct {
	t   *testing.T
	dir string
}

func newRepo(t *testing.T) repo {
	t.Helper()
	if _, err := exec.LookPath("changie"); err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("changie is not installed; CI must not skip these tests")
		}
		t.Skip("changie is not installed")
	}
	base := t.TempDir()
	origin := repo{t, filepath.Join(base, "origin.git")}
	r := repo{t, filepath.Join(base, "clone")}
	for _, dir := range []string{origin.dir, r.dir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	origin.run("git", "init", "-q", "--bare", "-b", "main")
	r.run("git", "init", "-q", "-b", "main")
	r.run("git", "remote", "add", "origin", origin.dir)
	for _, file := range []string{".changie.yaml", ".changes/header.tpl.md", "scripts/prepare-release.sh", "scripts/push-release.sh", "scripts/check-changelog.sh"} {
		data, err := os.ReadFile(filepath.Join("..", file))
		if err != nil {
			t.Fatal(err)
		}
		r.write(file, string(data))
	}
	r.write(".changes/unreleased/.gitkeep", "")
	r.write(".changes/v0.20260101.1.md", "## v0.20260101.1 - 2026-01-01\n### Added\n* The start\n")
	r.run("changie", "merge")
	r.commit("feat: the start")
	r.run("git", "tag", "v0.20260101.1")
	r.run("git", "push", "-q", "origin", "main", "v0.20260101.1")
	return r
}

// env drops git's variables, which a commit hook would point at the
// repository being committed.
func env() []string {
	var kept []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GIT_") {
			kept = append(kept, kv)
		}
	}
	return append(kept,
		"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com",
		"GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
}

func (r repo) try(name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir, cmd.Env = r.dir, env()
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func (r repo) run(name string, args ...string) string {
	r.t.Helper()
	out, err := r.try(name, args...)
	if err != nil {
		r.t.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
	return out
}

func (r repo) write(path, content string) {
	r.t.Helper()
	full := filepath.Join(r.dir, path)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o755); err != nil {
		r.t.Fatal(err)
	}
}

func (r repo) read(path string) string {
	r.t.Helper()
	data, err := os.ReadFile(filepath.Join(r.dir, path))
	if err != nil {
		r.t.Fatal(err)
	}
	return string(data)
}

func (r repo) commit(message string) {
	r.t.Helper()
	r.run("git", "add", "-A")
	r.run("git", "commit", "-q", "-m", message)
}

// mergePR merges a branch with one commit the way GitHub does.
func (r repo) mergePR(number, title string, change func()) {
	r.t.Helper()
	r.run("git", "checkout", "-q", "-b", "pr-"+number)
	change()
	r.commit(title)
	r.run("git", "checkout", "-q", "main")
	r.run("git", "merge", "-q", "--no-ff", "-m", "Merge pull request #"+number+" from o/pr-"+number, "-m", title, "pr-"+number)
}

func (r repo) wantLines(path string, want ...string) {
	r.t.Helper()
	content := r.read(path)
	for _, line := range want {
		if !strings.Contains(content, line+"\n") {
			r.t.Errorf("%s lacks %q:\n%s", path, line, content)
		}
	}
}

func TestReleaseBatchesFragmentsWithTheirPullRequest(t *testing.T) {
	r := newRepo(t)
	r.mergePR("7", "feat(x): a thing", func() {
		r.run("changie", "new", "--interactive=false", "--kind", "Added", "--body", "A thing")
	})
	r.mergePR("8", "fix(x): another", func() {
		r.run("changie", "new", "--interactive=false", "--kind", "Fixed", "--body", "Another thing")
	})
	r.run("git", "push", "-q", "origin", "main")
	r.run("scripts/prepare-release.sh", "v0.20260102.1")
	r.wantLines(".changes/v0.20260102.1.md", "### Added", "* A thing (#7)", "### Fixed", "* Another thing (#8)")
	if left, _ := filepath.Glob(filepath.Join(r.dir, ".changes/unreleased/*.yaml")); len(left) != 0 {
		t.Errorf("fragments left behind: %v", left)
	}
	r.run("scripts/push-release.sh", "v0.20260102.1")
	if tag, main := r.run("git", "ls-remote", "origin", "refs/tags/v0.20260102.1"), r.run("git", "ls-remote", "origin", "refs/heads/main"); tag[:40] != main[:40] {
		t.Errorf("tag and main differ: %s, %s", tag, main)
	}
	r.run("scripts/check-changelog.sh")
}

func TestReleaseWithoutFragmentsUsesMergeTitles(t *testing.T) {
	r := newRepo(t)
	r.mergePR("7", "feat(x): a thing", func() { r.write("a", "") })
	r.mergePR("8", "feat: second thing", func() { r.write("b", "") })
	r.mergePR("9", "fix(x)!: broken thing", func() { r.write("c", "") })
	r.write("d", "")
	r.commit("chore: pushed straight to main")
	r.run("scripts/prepare-release.sh", "v0.20260102.1")
	r.wantLines(".changes/v0.20260102.1.md", "* A thing (#7)", "* Second thing (#8)", "### Fixed", "* Broken thing (#9)", "### Changed", "* Pushed straight to main")
}

func TestReleaseMergesIntoAMainThatMovedOn(t *testing.T) {
	r := newRepo(t)
	r.mergePR("7", "feat: a thing", func() {
		r.run("changie", "new", "--interactive=false", "--kind", "Added", "--body", "A thing")
	})
	r.run("git", "push", "-q", "origin", "main")
	released := r.run("git", "rev-parse", "HEAD")
	// Pull request 8 lands while release 1 is being built.
	r.mergePR("8", "feat: a later thing", func() {
		r.run("changie", "new", "--interactive=false", "--kind", "Added", "--body", "A later thing")
	})
	r.run("git", "push", "-q", "origin", "main")
	r.run("git", "checkout", "-q", "--detach", released)
	r.run("scripts/prepare-release.sh", "v0.20260102.1")
	r.run("scripts/push-release.sh", "v0.20260102.1")

	r.run("git", "checkout", "-q", "--detach", "origin/main")
	r.run("git", "fetch", "-q", "origin")
	r.run("git", "checkout", "-q", "--detach", "origin/main")
	r.run("git", "merge-base", "--is-ancestor", "v0.20260102.1", "HEAD")
	r.run("scripts/check-changelog.sh")
	r.run("scripts/prepare-release.sh", "v0.20260102.2")
	r.wantLines(".changes/v0.20260102.2.md", "* A later thing (#8)")
	if strings.Contains(r.read(".changes/v0.20260102.2.md"), "A thing") {
		t.Error("an entry was released twice")
	}
}

func TestRejectedPushLeavesNoTagAndNoChangelog(t *testing.T) {
	r := newRepo(t)
	r.mergePR("7", "feat: a thing", func() {
		r.run("changie", "new", "--interactive=false", "--kind", "Added", "--body", "A thing")
	})
	r.run("git", "push", "-q", "origin", "main")
	before := r.run("git", "ls-remote", "origin")
	// As branch protection would: main refuses the push, tags do not.
	repo{t, filepath.Dir(r.dir)}.write("origin.git/hooks/update", "#!/bin/sh\n[ \"$1\" != refs/heads/main ]\n")

	r.run("scripts/prepare-release.sh", "v0.20260102.1")
	if out, err := r.try("scripts/push-release.sh", "v0.20260102.1"); err == nil {
		t.Errorf("a rejected push counted as success:\n%s", out)
	}
	if after := r.run("git", "ls-remote", "origin"); after != before {
		t.Errorf("origin changed:\n%s\nwant\n%s", after, before)
	}
}

func TestCheckChangelogCatchesDrift(t *testing.T) {
	tests := []struct {
		name  string
		drift func(r repo)
		want  string
	}{
		{"hand-edited changelog", func(r repo) { r.write("CHANGELOG.md", r.read("CHANGELOG.md")+"* sneaky\n") }, "not what 'changie merge' generates"},
		{"release without a file", func(r repo) {
			r.write("a", "")
			r.commit("feat: a")
			r.run("git", "tag", "v0.20260102.1")
		}, "< v0.20260102.1"},
		{"file without a release", func(r repo) {
			r.write(".changes/v0.20260103.1.md", "## v0.20260103.1 - 2026-01-03\n")
			r.run("changie", "merge")
		}, "> v0.20260103.1"},
		{"oldest file without a release", func(r repo) {
			r.write(".changes/v0.20251231.1.md", "## v0.20251231.1 - 2025-12-31\n")
			r.run("changie", "merge")
		}, "> v0.20251231.1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newRepo(t)
			r.run("scripts/check-changelog.sh")
			tt.drift(r)
			out, err := r.try("scripts/check-changelog.sh")
			if err == nil || !strings.Contains(out, tt.want) {
				t.Errorf("err = %v, want output with %q:\n%s", err, tt.want, out)
			}
		})
	}
}
