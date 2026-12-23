//go:build !windows

package main

import (
	"bytes"
	"os"
	"slices"
	"strings"
	"testing"
)

// usedOnly lists the content of packages/used.ts and of each line of
// packages/shared.ts that starts with "app", as a real command would follow
// what a suite uses.
const usedOnly = `
printf 'packages/used.ts\t%s\n' "$(git show "$1:packages/used.ts" | cksum)"
git show "$1:packages/shared.ts" | grep '^app' | while read -r name value; do
  printf 'packages/shared.ts#%s\t%s\n' "$name" "$value"
done`

func suiteWithInputs(script string) E2ESuite {
	return E2ESuite{
		Name:    "mobile",
		Paths:   []string{"packages/"},
		Ignore:  []string{"*.md"},
		Command: "true",
		Inputs:  []string{"sh", "-c", script, "sh"},
	}
}

func treeOfStaged(t *testing.T) string {
	t.Helper()
	tree, err := stagedTree()
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

func TestDecideE2EByInputs(t *testing.T) {
	tests := []struct {
		name    string
		stage   map[string]string
		runs    bool
		reason  string
		changed string
	}{
		{
			name:   "nothing the suite uses",
			stage:  map[string]string{"packages/other.ts": "2", "packages/shared.ts": "app one\nweb two\n", "packages/a.md": "2"},
			reason: "it uses nothing changed in packages (2 files); 1 ignored",
		},
		{
			name:    "one used file of two",
			stage:   map[string]string{"packages/used.ts": "2", "packages/other.ts": "2", "packages/a.md": "2"},
			runs:    true,
			reason:  "packages (1 file); 1 not used by it, 1 ignored",
			changed: "packages/used.ts",
		},
		{
			name:    "a used part of a shared file",
			stage:   map[string]string{"packages/shared.ts": "app two\nweb one\n"},
			runs:    true,
			reason:  "packages (1 file)",
			changed: "packages/shared.ts#app",
		},
		{
			name:    "a used part that is gone",
			stage:   map[string]string{"packages/shared.ts": "web one\n"},
			runs:    true,
			reason:  "packages (1 file)",
			changed: "packages/shared.ts#app",
		},
		{
			name:   "nothing under its paths",
			stage:  map[string]string{"docs/a.txt": "2"},
			reason: "no matching files",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stage := newE2ERepo(t)
			stage("packages/used.ts", "1")
			stage("packages/other.ts", "1")
			stage("packages/shared.ts", "app one\nweb one\n")
			commitAll(t)
			var files []string
			for name, content := range tt.stage {
				stage(name, content)
				files = append(files, name)
			}
			got := decideE2E(suiteWithInputs(usedOnly), files, treeOfStaged(t))
			if got.problem != nil {
				t.Fatal(got.problem)
			}
			if got.runs != tt.runs || got.reason != tt.reason || strings.Join(got.changed, ",") != tt.changed {
				t.Errorf("got runs=%v %q changed %q\nwant runs=%v %q changed %q", got.runs, got.reason, got.changed, tt.runs, tt.reason, tt.changed)
			}
		})
	}
}

func TestASuiteGoesByItsPathsWhenItsInputsCannotBeListed(t *testing.T) {
	stage := newE2ERepo(t)
	stage("packages/other.ts", "1")
	commitAll(t)
	stage("packages/other.ts", "2")
	for name, script := range map[string]string{
		"it fails":        "echo cannot follow x >&2; exit 1",
		"it says nothing": "true",
		"it is garbled":   "echo no digest",
		"it repeats":      `printf 'a\t1\na\t2\n'`,
	} {
		t.Run(name, func(t *testing.T) {
			var out bytes.Buffer
			config := E2EConfig{LockFile: t.TempDir() + "/e2e.lock", Suites: []E2ESuite{suiteWithInputs(script)}}
			if err := checkE2E(&out, []string{"packages/other.ts"}, false, config); err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{"goes by its paths, its inputs could not be listed", "End-to-end tests mobile runs for: packages (1 file)\n"} {
				if !strings.Contains(out.String(), want) {
					t.Errorf("output lacks %q:\n%s", want, out.String())
				}
			}
		})
	}
}

// A pass must be found again for what the suite tests, and only for that.
func TestE2EPassKeyGoesByInputs(t *testing.T) {
	stage := newE2ERepo(t)
	suite := suiteWithInputs(usedOnly)
	stage("packages/used.ts", "1")
	stage("packages/shared.ts", "app one\n")
	key := func(suite E2ESuite) string {
		t.Helper()
		got, err := e2ePassKey(suite, treeOfStaged(t))
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	before := key(suite)
	stage("packages/other.ts", "new")
	stage("packages/shared.ts", "app one\nweb two\n")
	if key(suite) != before {
		t.Error("a change the suite does not use lost its pass")
	}
	broken := key(suiteWithInputs("exit 1"))
	stage("packages/other.ts", "newer")
	if key(suiteWithInputs("exit 1")) == broken {
		t.Error("without a list of inputs, a change under its paths kept its pass")
	}
	stage("packages/used.ts", "2")
	if key(suite) == before {
		t.Error("a change the suite uses kept its pass")
	}
}

func TestAnnounceUnusedE2E(t *testing.T) {
	stage := newE2ERepo(t)
	stage("packages/used.ts", "1")
	stage("packages/shared.ts", "app one\n")
	commitAll(t)
	stage("packages/other.ts", "2")
	suite := suiteWithInputs(usedOnly)
	byPaths := E2ESuite{Name: "web", Paths: []string{"packages/"}}
	config := E2EConfig{Suites: []E2ESuite{byPaths, suite}}

	// Another check may hold the index's lock at that moment.
	if err := os.WriteFile(".git/index.lock", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	announceUnusedE2E(&out, []string{"packages/other.ts"}, config, "linux")
	want := "  ℹ End-to-end tests mobile does not run: it uses nothing changed in packages (1 file)\n"
	if out.String() != want {
		t.Errorf("got  %q\nwant %q", out.String(), want)
	}
	if err := os.Remove(".git/index.lock"); err != nil {
		t.Fatal(err)
	}

	stage("packages/used.ts", "2")
	out.Reset()
	announceUnusedE2E(&out, []string{"packages/used.ts"}, config, "linux")
	if out.Len() != 0 {
		t.Errorf("a suite that runs was announced: %q", out.String())
	}
}

func TestPrintChangedInputsNamesAFew(t *testing.T) {
	var out bytes.Buffer
	printChangedInputs(&out, strings.Split("a b c d e f g", " "))
	if got, want := out.String(), "    it uses: a, b, c, d, e and 2 more\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestChangedInputs(t *testing.T) {
	got := changedInputs(suiteInputs{"same": "1", "gone": "1", "new digest": "1"}, suiteInputs{"same": "1", "new digest": "2", "added": "1"})
	if want := []string{"added", "gone", "new digest"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
