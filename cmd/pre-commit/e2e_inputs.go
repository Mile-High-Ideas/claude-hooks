package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/milehighideas/claude-hooks/internal/checknames"
)

// inputsTimeout ends a suite's inputs command that hangs; the suite then goes
// by its paths.
const inputsTimeout = 3 * time.Minute

// suiteInputs is what a suite tests in one tree: a digest of each input, by its
// name. A name is a file, or "<file>#<part>" for a part of one.
type suiteInputs map[string]string

// parseInputs reads an inputs command's output: "<name>\t<digest>" per line.
func parseInputs(output []byte) (suiteInputs, error) {
	inputs := suiteInputs{}
	for _, line := range strings.Split(string(output), "\n") {
		line = strings.TrimSuffix(line, "\r")
		if line == "" {
			continue
		}
		name, digest, ok := strings.Cut(line, "\t")
		if !ok || name == "" || digest == "" {
			return nil, fmt.Errorf("not \"<name>\\t<digest>\": %q", line)
		}
		if _, twice := inputs[name]; twice {
			return nil, fmt.Errorf("%q is listed twice", name)
		}
		inputs[name] = digest
	}
	if len(inputs) == 0 {
		return nil, errors.New("no inputs listed")
	}
	return inputs, nil
}

// inputsReader runs inputs commands, each once for a tree: two suites with the
// same command share the answer.
type inputsReader struct {
	mu    sync.Mutex
	known map[string]func() (suiteInputs, error)
}

var e2eInputs = &inputsReader{known: map[string]func() (suiteInputs, error){}}

// read lists what suite tests in tree, by running its Inputs command with the
// tree as its last argument, from the repository's root.
func (r *inputsReader) read(suite E2ESuite, tree string) (suiteInputs, error) {
	root, err := os.Getwd()
	if err != nil {
		return nil, fmt.Errorf("find the repository: %w", err)
	}
	key := strings.Join(append(slices.Clone(suite.Inputs), root, tree), "\x00")
	r.mu.Lock()
	once, ok := r.known[key]
	if !ok {
		once = sync.OnceValues(func() (suiteInputs, error) { return listInputs(suite.Inputs, tree) })
		r.known[key] = once
	}
	r.mu.Unlock()
	return once()
}

func listInputs(command []string, tree string) (suiteInputs, error) {
	ctx, cancel := context.WithTimeout(context.Background(), inputsTimeout)
	defer cancel()
	args := append(slices.Clone(command[1:]), tree)
	cmd := exec.CommandContext(ctx, command[0], args...)
	cmd.WaitDelay = time.Second
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	output, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, fmt.Errorf("%s took longer than %s", command[0], inputsTimeout)
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %s", err, lastLine(stderr.String()))
	}
	return parseInputs(output)
}

// lastLine is the last line of text that says something.
func lastLine(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

// changedInputs names the inputs that differ between two trees, sorted.
func changedInputs(before, after suiteInputs) []string {
	changed := map[string]bool{}
	for name, digest := range after {
		if before[name] != digest {
			changed[name] = true
		}
	}
	for name := range before {
		if _, ok := after[name]; !ok {
			changed[name] = true
		}
	}
	return slices.Sorted(maps.Keys(changed))
}

// key identifies the inputs' whole content.
func (i suiteInputs) key() string {
	hash := sha256.New()
	for _, name := range slices.Sorted(maps.Keys(i)) {
		_, _ = fmt.Fprintf(hash, "%s\t%s\n", name, i[name]) // hash.Hash writes never fail
	}
	return hex.EncodeToString(hash.Sum(nil))
}

// e2eDecision is whether a suite runs for a commit, and why.
type e2eDecision struct {
	runs   bool
	reason string
	// changed names the inputs that differ, for a suite with Inputs that runs.
	changed []string
	// problem is why the suite's inputs could not be listed; its paths decided.
	problem error
}

// decideE2E says whether suite runs for files. Its paths come first: when none
// holds a changed file it does not run. A suite with Inputs then runs only if
// one of them differs between HEAD and staged, a tree of what is staged.
func decideE2E(suite E2ESuite, files []string, staged string) e2eDecision {
	reason := suite.files().Reason(files)
	byPaths := e2eDecision{runs: reason.Runs(), reason: reason.String()}
	if len(suite.Inputs) == 0 || !byPaths.runs {
		return byPaths
	}
	changed, err := stagedInputChanges(suite, staged)
	if err != nil {
		byPaths.problem = err
		return byPaths
	}
	if len(changed) == 0 {
		return e2eDecision{reason: "it uses nothing changed in " + reason.String()}
	}
	return e2eDecision{runs: true, reason: usedReason(suite.files(), files, changed), changed: changed}
}

func stagedInputChanges(suite E2ESuite, staged string) ([]string, error) {
	if staged == "" {
		return nil, errors.New("the staged files could not be read")
	}
	head, err := gitOutputString("rev-parse", "--verify", "--quiet", "HEAD^{tree}")
	if err != nil {
		return nil, err
	}
	before, err := e2eInputs.read(suite, head)
	if err != nil {
		return nil, err
	}
	after, err := e2eInputs.read(suite, staged)
	if err != nil {
		return nil, err
	}
	return changedInputs(before, after), nil
}

// usedReason counts the changed files that hold a changed input by the suite's
// paths, and the rest of the changed files under them.
func usedReason(files checknames.SuiteFiles, changedFiles, inputs []string) string {
	holds := map[string]bool{}
	for _, name := range inputs {
		file, _, _ := strings.Cut(name, "#")
		holds[file] = true
	}
	var used []string
	unused := 0
	for _, file := range changedFiles {
		listed, ignored := files.Match(file)
		switch {
		case holds[file] || ignored:
			used = append(used, file)
		case listed != "":
			unused++
		}
	}
	reason := files.Reason(used)
	if !reason.Runs() {
		// Such as a file that only now is part of what the suite tests.
		return "its inputs changed"
	}
	reason.Unused = unused
	return reason.String()
}

// shownInputs is how many changed inputs the log names.
const shownInputs = 5

func printChangedInputs(w io.Writer, changed []string) {
	if len(changed) == 0 {
		return
	}
	more := ""
	if len(changed) > shownInputs {
		more = fmt.Sprintf(" and %d more", len(changed)-shownInputs)
		changed = changed[:shownInputs]
	}
	_, _ = fmt.Fprintf(w, "    it uses: %s%s\n", strings.Join(changed, ", "), more)
}

// stagedTreeAside is stagedTree without the index's lock, for a time when other
// checks may be staging files: it reads a copy of the index.
func stagedTreeAside() (string, error) {
	index, err := gitOutputString("rev-parse", "--git-path", "index")
	if err != nil {
		return "", err
	}
	if own := os.Getenv("GIT_INDEX_FILE"); own != "" {
		index = own
	}
	content, err := os.ReadFile(index)
	if err != nil {
		return "", fmt.Errorf("read the index: %w", err)
	}
	dir, err := os.MkdirTemp("", "e2e-index-")
	if err != nil {
		return "", fmt.Errorf("copy the index: %w", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	copied := filepath.Join(dir, "index")
	if err := os.WriteFile(copied, content, 0o600); err != nil {
		return "", fmt.Errorf("copy the index: %w", err)
	}
	cmd := exec.Command("git", "write-tree")
	cmd.Env = append(os.Environ(), "GIT_INDEX_FILE="+copied)
	output, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git write-tree: %w", err)
	}
	return strings.TrimSpace(string(output)), nil
}

// announceUnusedE2E says at the start of a run which suites its inputs rule
// out, so the dashboard need not list them until the e2e check starts, after
// e2eConfig.startAfter. checkE2E decides again, on what is staged by then.
func announceUnusedE2E(w io.Writer, files []string, config E2EConfig, goos string) {
	suites, err := onlyNamedSuites(config.Suites, config.Only)
	if err != nil {
		return
	}
	suites = slices.DeleteFunc(slices.Clone(suites), func(s E2ESuite) bool {
		return len(s.Inputs) == 0 || s.OnDemand || config.asksFor(s.Name) || !s.files().Reason(files).Runs()
	})
	if len(suites) == 0 {
		return
	}
	staged, err := stagedTreeAside()
	if err != nil {
		return
	}
	for _, suite := range suites {
		if len(suite.OS) > 0 && !slices.Contains(suite.OS, goos) {
			continue
		}
		if decision := decideE2E(suite, files, staged); !decision.runs {
			printE2EDecision(w, suite, decision)
		}
	}
}
