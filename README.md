# Claude Hooks

A collection of hooks and tools for [Claude Code](https://claude.ai/claude-code) that enforce code quality, prevent destructive operations, and automate common tasks.

## Tools

### PreToolUse Hooks

These hooks run before Claude executes a tool, blocking disallowed operations.

| Tool | Description |
|------|-------------|
| [block-destructive-commands](docs/block-destructive-commands.md) | Prevents dangerous CLI commands (rm -rf, git reset --hard, etc.) and blocks destructive git operations |
| [block-generated-files](cmd/block-generated-files/) | Blocks modifications to auto-generated data-layer directories |
| [block-infrastructure](docs/block-infrastructure.md) | Protects critical config files from modification |
| [block-lint-workarounds](docs/block-lint-workarounds.md) | Catches underscore prefixes and suppression comments |
| [block-pre-commit-exceptions](cmd/block-pre-commit-exceptions/) | Stops agents from excluding paths or turning features off in `.pre-commit.json` |
| [block-redundant-createdat](cmd/block-redundant-createdat/) | Blocks new `createdAt` fields in Convex schemas, which have `_creationTime` |
| [docs-tracker](docs/docs-tracker.md) | Enforces documentation reading before code edits |
| [enforce-tests-on-commit](docs/enforce-tests-on-commit.md) | Requires tests for modified source files |
| [validate-convex](cmd/validate-convex/) | Lints an edited Convex file with oxlint and blocks on the rules in `.convex-lint.json` |

### PostToolUse Hooks

These hooks run after Claude executes a tool, automating follow-up tasks.

| Tool | Description |
|------|-------------|
| [auto-convex-gen](cmd/auto-convex-gen/) | Re-runs convex-gen automatically when Convex source files are edited |
| [auto-lingui-extract](cmd/auto-lingui-extract/) | Runs a package's `lingui:extract` when a file with a Lingui macro is edited (`.lingui-gen.json`) |
| [auto-tiers-gen](cmd/auto-tiers-gen/) | Runs a project's own command when a watched config file is edited (`.tiers-gen.json`) |
| [format-on-save](cmd/format-on-save/) | Runs Prettier on files after Edit/Write operations |
| [markdown-formatter](docs/markdown-formatter.md) | Auto-formats markdown with code fence language tags |
| [smart-lint](docs/smart-lint.md) | Runs appropriate linters based on project type |
| [smart-test](docs/smart-test.md) | Runs relevant tests after file modifications |
| [track-edited-files](docs/track-edited-files.md) | Tracks source/test file edits per session |

### Code Generation

| Tool | Description |
|------|-------------|
| [convex-gen](docs/convex-gen.md) | Generates React hooks and TypeScript types from Convex functions |

### Pre-commit Checks

| Tool | Description |
|------|-------------|
| [pre-commit](docs/pre-commit.md) | Orchestrates all pre-commit validation checks |
| [changelog-add](docs/changelog-add.md) | Creates changelog fragments with conventional commit format |
| [commit-queue](docs/commit-queue.md) | Runs commits through a machine-wide, first-come-first-served queue so only N pre-commit suites run at once, here or on worker machines, with a [dashboard](docs/commit-queue.md#dashboard) |
| [validate-frontend-structure](docs/validate-frontend-structure.md) | Enforces CRUD folder organization |
| [validate-srp](docs/validate-srp.md) | Validates Single Responsibility Principle |
| [validate-test-files](docs/validate-test-files.md) | Ensures components have required tests |
| [validate-next](docs/validate-next.md) | Validates Next.js public/ asset references and internal links resolve |

## Installation

### From a release

Each [release](https://github.com/Mile-High-Ideas/claude-hooks/releases) has an archive of all the programs for macOS (arm64, amd64), Linux (arm64, amd64) and Windows (amd64):

```bash
gh release download --repo Mile-High-Ideas/claude-hooks --pattern '*darwin-arm64*'
mkdir -p ~/.local/bin && tar -xzf claude-hooks-darwin-arm64.tar.gz -C ~/.local/bin
```

`go install …@latest` does not work for this: it picks an old `v1.0.0` tag over the dated releases.

### From source

Needs [Go](https://go.dev), a C compiler (for tree-sitter) and [just](https://just.systems). [bun](https://bun.sh) is needed for the dashboard page; without it, `commit-queue` is built with a placeholder page.

```bash
git clone https://github.com/Mile-High-Ideas/claude-hooks.git
cd claude-hooks
just build     # everything, into bin/
just install   # the same, then links ~/.local/bin to it
```

`just install` makes links, not copies: each later build in that checkout is live at once. Put `~/.local/bin` before `/usr/local/bin` on your `PATH`.

## Configuration

Add hooks to your Claude Code settings (`~/.claude/settings.json`):

```json
{
  "hooks": {
    "PreToolUse": [
      {
        "matcher": "Bash",
        "hooks": [
          {
            "type": "command",
            "command": "/path/to/claude-hooks/bin/block-destructive-commands"
          }
        ]
      }
    ]
  }
}
```

## Development

```bash
just                # list every recipe
just setup-hooks    # once per clone: turn on the commit hook
just test           # run the Go tests
just smart-lint     # build one program into bin/
just clean          # remove what was built
just outdated       # packages and Go modules with a newer version
```

The commit hook (`.githooks/pre-commit`) runs this repository's own `pre-commit`, the checks of `web/` when it changed, and `go test ./...`. The tests also run on Linux for every pull request.

The commit queue's dashboard page is a React app in `web/`, built with bun apart from the Go code. `just web` shows a change to it in the running dashboard without a new binary; see [Changing the page](docs/commit-queue.md#changing-the-page).

[CLAUDE.md](CLAUDE.md) has what is easy to get wrong here, for agents and people.

## Versions and changelog

Releases are dated: `v0.20261222.3` is the third release of December 22, 2026 (UTC). [CHANGELOG.md](CHANGELOG.md) lists them back to the first one with the commit queue dashboard. `commit-queue version` prints the version a binary was built as. A local `just` build says how far it is from a release, such as `v0.20261222.3-2-g0e66a63-dirty`.

Every change to Go code or to the dashboard page needs a changelog entry, which the pre-commit hook checks:

```bash
brew install changie
changie new --kind Fixed --body "The dashboard no longer ..."
```

Pass `--interactive=false` from a script or an agent. Write the entry for someone who uses the tools, and leave the pull request number out: the release fills it in. Commit the file it writes to `.changes/unreleased/`.

Merging to `main` releases (`.github/workflows/auto-release.yml`), unless the change is only to `web/`, the docs or the scripts, which go out with the next release. The workflow picks the version, turns the unreleased entries into `.changes/<version>.md`, regenerates `CHANGELOG.md`, builds the binaries as that version, and pushes the changelog commit to `main` with the version's tag. A merge that brings no entry is still released, with the pull request's title as its entry. Merges that land while a release is being built go out together in the one after it. To put several pull requests in a single release, merge all but the last with `[skip ci]` in the merge commit's message.

Never edit `CHANGELOG.md` by hand: fix the file in `.changes/` and run `changie merge`. `scripts/check-changelog.sh` checks that the changelog is up to date and that every release has an entry; CI runs it on every pull request. The `.txt` files in `.changelog/` are entries from before changie; nothing reads them.

## License

MIT
