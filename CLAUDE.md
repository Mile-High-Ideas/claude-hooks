# claude-hooks

Go programs for Claude Code hooks and pre-commit checks, one per folder in `cmd/`, with shared code in `internal/`. `web/` is the commit queue dashboard's page, a React app. Start with [README.md](README.md); each tool's details are in `docs/`.

## Commands

| Command | What it does |
|---------|--------------|
| `just <tool>` | Build one program into `bin/` |
| `just build` | Build all of them |
| `just test` | `go test ./...` |
| `just web-check` | Format, lint, type check and test `web/` (bun) |
| `just web` | Build the dashboard page and install it for the running dashboard |
| `just web-dev` | The page with live reload. Its buttons act on the real queue |
| `just outdated` | Packages and Go modules with a newer version |

`web/` uses bun only, never npm, pnpm or yarn.

## Traps

- **`bin/` can be live.** `just install` links `~/.local/bin` to the `bin/` of the checkout it ran in. Building there replaces what every repository's commits run, at once. To try a change, build elsewhere (`go build -o <folder>/ ./cmd/<tool>`) or work in another worktree.
- **`go build ./cmd/commit-queue` has no dashboard page**, only a placeholder. `just commit-queue` builds the page in, when bun is installed.
- **Do not start a second dashboard on the real queue to try something.** It also records history and probes the workers. Set `COMMIT_QUEUE_DIR` to an empty folder and pick another `--port`.
- **Tests inherit the environment.** A queued commit hands its hook `COMMIT_QUEUE_*` variables, and code under test acts on them: it once wrote sample steps into the real run. `.githooks/pre-commit` clears them; a new variable that `commit-queue run` sets belongs in its list.
- **Nothing in the tests may start its own executable.** `TestNothingStartsItsOwnExecutable` lists the files that may look up their own path, each with a reason.

## Conventions

- A change to Go code or to `web/` needs a changelog entry: `changie new --kind Fixed --body "..." --interactive=false`. Never edit `CHANGELOG.md`.
- A package without a test fails the commit.
- The dashboard page and server are built apart, so either can be older than the other. A field the page newly reads from the API must be allowed to be missing.
- `web/src/lib/types.ts` mirrors the JSON of `internal/queuedash`. Change them together.
- In `web/`, use shadcn components before custom markup, and sheets rather than dialogs. Text is cut off only by `CutText`, which shows the whole of it on hover and focus.
- What a commit's checks said is in `analysis-reports/<branch>_<stamp>/`; a failed one also has a `findings.txt`.
- A commit runs the Go tests on this machine only. A pull request also runs them on Linux, so look at its checks for what fails only there.

## Releases

A push to `main` that touches Go code, the `justfile` or a workflow is released at once (`.github/workflows/auto-release.yml`). A change to `web/` or the docs alone is not; it goes out with the next release. To put several pull requests in one release, merge all but the last with `[skip ci]` in the merge commit's message.
