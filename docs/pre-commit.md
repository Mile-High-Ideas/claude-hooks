# Pre-commit Hook Tool

**Repository:** [claude-hooks](https://github.com/milehighideas/claude-hooks) (`cmd/pre-commit`)

A comprehensive Go-based pre-commit hook that validates code quality, enforces architectural patterns, and prevents common issues before code is committed. Runs checks in parallel for speed and provides detailed reporting.

## Overview

The pre-commit tool is designed to be used as a Git hook that runs automatically before commits, but can also run standalone for checking arbitrary directories. It performs multiple validation checks simultaneously to catch issues early in the development process.

## Usage

### As a Git Pre-commit Hook (Default)

The tool automatically detects staged files and runs applicable checks:

```bash
pre-commit
```

The tool will:

1. Load configuration from `.pre-commit.json`
2. Identify affected apps and shared packages
3. Run enabled checks in parallel
4. Report failures with actionable errors

### Standalone Mode

Check all files in a directory without Git context:

```bash
pre-commit --standalone --path <directory>
```

Example:

```bash
pre-commit --standalone --path ./apps/mobile
```

### All-Files Mode

Run the full suite, exactly as a commit would, over every tracked file instead
of the staged ones:

```bash
pre-commit --all-files
```

Every app counts as affected, so lint, typecheck, tests, Convex validation and
the Go checks all run. Use it for a CI audit, or on a machine whose hooks were
never installed. It differs from a commit in four ways:

- No commit is being made, so `branchProtection` and `changelog` are skipped,
  and no lock is taken.
- `lintStaged`, `tiersGen` and `linguiExtract` are skipped, because they rewrite
  or stage files. Lint runs without `--fix` for the same reason.
- Nothing counts as newly added, so every file is checked as an existing one.
- The staged-mode ratchets (`missingTestsCheck`, `stubTestCheck`, SRP strict on
  staged) apply to every file, so debt they grandfather shows up.

`--standalone` is a different mode: it runs a reduced set of static checks over
a directory and cannot be combined with `--all-files`.

### Run Specific Check

Run only one check instead of all enabled checks:

```bash
pre-commit --check <check-name>
```

### Split the Suite Across CI Jobs

`--app` and `--skip` narrow a run so one suite can be spread over parallel
runners, each with the machine to itself:

```bash
pre-commit --all-files --check tests --app web      # one app's tests
pre-commit --all-files --check convexValidation     # one check
pre-commit --all-files --skip lint,typecheck,tests,convexValidation,goLint,goTests
                                                    # everything else
```

- `--app <name>[,<name>…]` keeps only those apps from `.pre-commit.json >
  apps`, in any mode.
- `--skip <feature>[,<feature>…]` turns those features off (by their
  `.pre-commit.json` names) and runs the normal pipeline. It covers checks that
  `--check` has no case for, such as `dataLayerCheck` and
  `redundantCreatedAtCheck`.
- An unknown app or feature name is an error, so a typo cannot pass by checking
  nothing. `--skip` with `--check` is rejected.

## Command Line Arguments and Flags

### Primary Flags

- `--all-files` - Run the full suite over every tracked file instead of the staged ones
- `--standalone` - Run without git context, checking all files in a path
- `--path <directory>` - Directory to check in standalone mode (required with `--standalone`)
- `--check <check-name>` - Run only a specific check by name
- `--app <name>[,<name>…]` - Check only these apps
- `--skip <feature>[,<feature>…]` - Turn these features off and run the rest
- `--list` - List all available checks
- `--config <path>` - Path to `.pre-commit.json` config file (defaults to project root)
- `--report-dir <directory>` - Write detailed analysis reports to this directory
- `--e2e-suites <name>[,<name>…]` - Run these end-to-end suites — see [End-to-End Tests](#end-to-end-tests)
- `--with-e2e <name>[,<name>…]` - Also run these end-to-end suites, whatever the commit changed — see [End-to-End Tests](#end-to-end-tests)

### Examples

```bash
# List all available checks
pre-commit --list

# Run only SRP check
pre-commit --check srp

# Check specific directory standalone
pre-commit --standalone --path ./packages/ui

# Use custom config file
pre-commit --config ./custom-config.json

# Generate detailed reports
pre-commit --report-dir ./analysis-reports
```

## Available Checks

Run `pre-commit --list` to see all available checks. Currently supported:

| Check               | Purpose                                               |
| ------------------- | ----------------------------------------------------- |
| `lint`              | ESLint or oxlint across the affected apps             |
| `typecheck`         | `tsc` (or `tsgo`) across the affected apps            |
| `tests`             | Run test suites for affected apps                     |
| `changelog`         | Validate changelog entries exist                      |
| `consoleCheck`      | Check for console.log statements                      |
| `frontendStructure` | Validate CRUD folder structure in components          |
| `srp`               | Single Responsibility Principle validation (TypeScript) |
| `srpNative`         | Structural SRP for Swift/Kotlin (file/type/function length, one type per file) |
| `mockCheck`         | Ensure tests use `__mocks__/` instead of inline mocks |
| `testFiles`         | Ensure test files exist for source files              |
| `vitestAssertions`  | Ensure vitest configs have `requireAssertions: true`  |
| `testCoverage`      | Check source files have corresponding test files      |
| `stubTestCheck`     | Ban `expect(true).toBe(true)` stub tests (per-app scoped) |
| `missingTestsCheck` | Ban source files without co-located `.test.ts(x)` (per-app scoped) |
| `testQuality`       | Ban tests that only check that an export exists (`toBeDefined`, `typeof`) |
| `testSubstanceCheck` | Ban tests too thin for their source — see [Test Substance Check](#test-substance-check-testsubstancecheck) |
| `goLint`            | Go linting (when enabled)                             |
| `goTests`           | `go test` in the modules of `goTests.modules`         |
| `goMissingTestsCheck` | Ban Go packages without a `_test.go`                |
| `convexValidation`  | Convex functions compile (when enabled) — see [modes](#convex-validation-modes) |
| `convexCheck`       | Convex lint rules on changed files under `appPaths`, blocking on `errorRules`, both in `.convex-lint.json` |
| `redundantCreatedAtCheck` | Ban `createdAt` fields in Convex schemas (use `_creationTime`) |
| `dataLayerCheck`    | Ban direct Convex imports where the data layer should be used |
| `buildCheck`        | Build verification (when enabled)                     |
| `bundleCheck`       | Run app bundlers (such as `expo export`) without a native compile |
| `nativeBuild`       | Compile native apps (iOS, Android) whose files changed |
| `maestroValidation` | Check that the `id:` selectors of Maestro flows exist as `testID`s in the source |
| `e2e`               | End-to-end suites whose paths changed, one at a time, with a timeout — see [End-to-End Tests](#end-to-end-tests) |
| `oracles`           | Oracle (property) test suites whose paths changed, as a check of their own — see [Oracles](#oracles) |
| `nextImageCheck`    | Verify Next.js `public/` asset references resolve (static) |
| `nextLinkCheck`     | Verify Next.js internal links resolve (static / crawl / both) |

See [validate-next](validate-next.md) for the Next.js checks, which are also
available as a standalone binary.

## Convex validation modes

`convexValidation` runs the project's installed Convex CLI. `convex.mode`
chooses how:

| mode | command | touches the deployment? |
| --- | --- | --- |
| `codegen` (default) | `convex codegen --typecheck enable` | **No.** The CLI documents it as "This doesn't modify the code running on the deployment." |
| `dev` | `convex dev --once` | **Yes — it deploys.** |

```jsonc
"convex": {
  "path": "packages/backend",
  "mode": "codegen"  // omit for the same thing
}
```

**`dev` mode deploys.** Step 2 of `convex dev` is documented as "pushes code to
the configured dev deployment", and `--once` includes it. The deployment is
whatever `CONVEX_DEPLOY_KEY` names — so if that points at production,
committing is a production deploy. Worse, the push happens inside the check:
a commit rejected by a later gate can still have deployed, leaving code serving
production with no commit to point at.

This was the default until Mile-High-Ideas/claude-hooks#3. It is retained for
anyone who wants server-side push validation — whether the deployment accepts
these indexes and schema — and accepts that cost.

`codegen` keeps schema parsing, code generation, component bundling and
TypeScript. It is also the stricter typecheck: `convex dev` defaults
`--typecheck` to `try`, which silently skips when tsc cannot run, so the `dev`
path can pass without typechecking anything.

`successMarker` applies only to `dev`. `codegen` prints no completion line and
is judged on exit status.

### Staging what codegen regenerates

`codegen` rewrites `convex/_generated` in the working tree. A commit that adds
a backend module changes `api.d.ts` there, and that file has to be in the
commit. `stageGenerated` stages it as soon as validation passes:

```jsonc
"convex": {
  "path": "packages/backend",
  // Relative to the repository root. Default: nothing is staged.
  "stageGenerated": ["packages/backend/convex/_generated"]
}
```

A hook that stages the folder itself after `pre-commit` ends gets it into the
commit too, but too late for the end-to-end suites: their passes are recorded
for what is staged when they start, so `--publish-e2e-passes` finds no pass for
the commit.

- Nothing is staged when validation fails, or under `--all-files` and
  `--check convexValidation`.
- Only the listed paths are staged, with every change in them, so list only
  what the project generates. `.`, a path outside the repository and patterns
  fail at config load.
- The end-to-end check waits for Convex validation when this is set, whatever
  `e2eConfig.startAfter` says.
- If another check then fails, the files stay staged.
- A `pre-commit` older than this setting ignores it, so a hook should keep
  staging the folder itself as well until every machine is updated.

### Production guard

Before either mode runs, the check refuses to validate against a production
deployment. It looks at `CONVEX_DEPLOY_KEY` and `CONVEX_DEPLOYMENT` in the
process environment and in `.env.local` / `.env` under `convex.path` (the files
the Convex CLI loads), and blocks the commit when either starts with `prod:`.

The refusal names the variable and the file it came from, never its value, and
tells the developer to run `just convex-local-setup` to point the checkout at a
local deployment. `anonymous:`, `local:`, `dev:` and `preview:` values pass.

Why: `codegen` is read-only, but it still needs a credential, and when the only
credential in a checkout is the production deploy key, every worktree and agent
session that commits ends up holding it. A `"mode": "dev"` typo with that key in
place is a production deploy.

The guard is on by default. To turn it off:

```jsonc
"convex": {
  "path": "packages/backend",
  "refuseProductionDeployment": false
}
```

## Configuration

The tool uses a `.pre-commit.json` file in the project root. Create this file to enable and configure checks.

### Configuration File Structure

```json
{
  "packageManager": "pnpm",
  "env": {
    "NODE_OPTIONS": "--max-old-space-size=8192"
  },
  "apps": {
    "web": {
      "path": "apps/web",
      "filter": "@myorg/web",
      "testCommand": "test",
      "nodeMemoryMB": 8192
    },
    "mobile": {
      "path": "apps/mobile",
      "filter": "@myorg/mobile"
    }
  },
  "sharedPaths": ["packages/", "tsconfig.json", ".eslintrc"],
  "reportDir": "./analysis-reports",
  "features": {
    "lint": true,
    "typecheck": true,
    "lintStaged": true,
    "fullLintOnCommit": false,
    "tests": true,
    "changelog": true,
    "consoleCheck": true,
    "branchProtection": false,
    "goLint": false,
    "convexValidation": false,
    "buildCheck": false,
    "frontendStructure": true,
    "srp": true,
    "fullSRPOnCommit": false,
    "testFiles": true,
    "mockCheck": true,
    "vitestAssertions": true,
    "testCoverage": true,
    "stubTestCheck": true,
    "missingTestsCheck": true
  },
  "protectedBranches": ["main", "production"],
  "changelogExclude": ["^docs/", "^README"],
  "changelog": {
    "mode": "global",
    "globalDir": ".changelog",
    "apps": []
  },
  "consoleAllowed": ["scripts/", "cli/"],
  "typecheckFilter": {
    "errorCodes": ["TS2589", "TS2742"],
    "excludePaths": ["__tests__/", ".test.", ".spec."],
    "skipLibCheck": true,
    "useBuildMode": false
  },
  "lintFilter": {
    "rules": [],
    "excludePaths": ["__tests__/", ".test."],
    "linter": "eslint"
  },
  "lintStagedConfig": {
    "packageManager": "pnpm",
    "env": {
      "COREPACK_ENABLE_STRICT": "0"
    }
  },
  "goLint": {
    "paths": ["./pre-commit", "./other-go-packages"],
    "tool": "golangci-lint"
  },
  "convex": {
    "path": "apps/backend/convex",
    "successMarker": "Convex functions ready!"
  },
  "build": {
    "apps": ["web", "mobile"]
  },
  "mockCheck": {
    "enforceDirectory": true
  },
  "testConfig": {
    "affectedOnly": false,
    "runOnSharedChanges": true,
    "appOverrides": {
      "web": {
        "enabled": true,
        "onlyWhenAffected": true
      },
      "mobile": {
        "enabled": false
      }
    }
  },
  "testCoverageConfig": {
    "appPaths": ["apps/portal", "apps/mobile"],
    "requireTestFolders": [
      "hooks",
      "read",
      "create",
      "update",
      "delete",
      "utils"
    ],
    "excludeFiles": ["index.ts", "*.types.ts"],
    "excludePaths": ["__tests__/", "fixtures/"]
  },
  "srpConfig": {
    "appPaths": ["apps/portal", "apps/mobile"],
    "excludePaths": ["data-layer/", "providers/"],
    "hideWarnings": false
  },
  "stubTestCheckConfig": {
    "mode": "all",
    "appPaths": ["apps/portal", "packages/ui"],
    "excludePaths": ["apps/portal/legacy"]
  }
}
```

#### Stub Test Check (`stubTestCheck`)

Detects test files whose every `expect()` call is the `expect(true).toBe(true)` placeholder — tests that look like tests but verify nothing. Shares its detector with `validate-test-files`, so the hook that prevents new stubs at Write/Edit time and this commit-time gate can never drift.

```jsonc
"stubTestCheckConfig": {
  // "all" (default) — walk appPaths and fail on ANY stub, including files
  // this commit didn't touch. Use this as a "ratchet": once an app is
  // stub-free, enabling it locks in that state forever.
  //
  // "staged" — only flag test files currently staged. Lighter-weight;
  // redundant with the validate-test-files PreToolUse hook but useful
  // as a belt-and-suspenders commit gate.
  "mode": "all",

  // Substring match on project-relative path. Empty = scan entire project.
  "appPaths": ["apps/portal", "packages/ui"],

  // Always wins over appPaths. Substring match.
  "excludePaths": ["apps/portal/legacy"]
}
```

Progressive cleanup: start with `appPaths: []` (nothing enforced), clean one app, add it to `appPaths`. Repeat until every app is in the list. Same idiom the `-list-stubs` flag on `validate-test-files` supports for auditing.

#### Test Substance Check (`testSubstanceCheck`)

Compares each source file with its test, for tests that exist but exercise little. All settings are optional:

```jsonc
"testSubstanceCheckConfig": {
  "mode": "staged",              // default; "all" walks every app path
  "appPaths": ["apps/portal"],
  "excludePaths": [],            // always wins over appPaths
  "minTestSourceRatio": 0.3,     // test lines / source lines; 0 turns it off
  "branchToItRatio": 4,          // at most 4 branches per it(); 0 turns it off
  "minSourceLOCForCheck": 50,    // shorter sources skip those two
  "requireInteraction": true,    // a React component's test must interact with it
  "allowTautological": false     // expect(x).toBe(x) is a violation
}
```

#### Bundle, native build and Maestro checks

```jsonc
"bundleCheckConfig": {
  "apps": ["mobile"],            // names from the top-level "apps"
  "script": "bundle:check"       // default
},
"nativeBuild": {
  "apps": [{
    "name": "iOS Maps",
    "path": "apps/ios",          // staged files under it start the build
    "dir": "apps/ios",           // where the command runs
    "command": "xcodebuild",
    "args": ["-scheme", "Maps", "build"],
    "extensions": [".swift"]     // only when these change
  }]
},
"maestroValidation": {
  "flowsDir": "apps/mobile/.maestro/flows",
  "sourceDirs": ["apps/mobile/app", "packages/mobile-ui/src"],
  "excludeDirs": []              // added to the built-in ones
}
```

#### Go tests and missing Go tests

```jsonc
"goTests": {
  "modules": ["."],              // default
  "affectedOnly": false          // true tests only the folders of staged files
},
"goMissingTestsCheckConfig": {
  "mode": "staged",              // default; "all" checks every package
  "appPaths": ["cmd", "internal"],
  "excludePaths": []
}
```

#### Missing Tests Check (`missingTestsCheck`)

Detects source files that have no co-located test — the symmetric counterpart to `stubTestCheck`. Same shape, same semantics:

```jsonc
"missingTestsCheckConfig": {
  // "all" (default) — walk appPaths and fail on ANY source file that
  //   lacks a *.test.ts(x). Ratchet: once clean, stays clean.
  // "staged" — only flag staged source files missing tests. Lighter
  //   weight; overlaps with enforce-tests-on-commit but keeps all the
  //   test-related gates in one binary.
  "mode": "all",

  // Substring match on project-relative path. Empty = scan entire project.
  "appPaths": ["packages/backend", "apps/web"],

  // Always wins over appPaths.
  "excludePaths": ["packages/backend/convex/_generated"]
}
```

Files that are automatically skipped (never require a test, regardless of scope):

- Test files (`.test.ts[x]`, `.spec.ts[x]`, `.e2e.ts[x]`, `.maestro.yaml`)
- Barrels (`index.ts`, `index.tsx`)
- Type definitions (`.d.ts`, `.types.ts[x]`, anything under `/types/`)
- Layout files (`_layout.ts[x]`)
- Config files (`*.config.ts[x]`)
- Anything under `node_modules`, `.git`, `_generated`, `dist`, `build`, `.next`, `.turbo`, `.vercel`, `__mocks__`, `__tests__`

A `.spec.ts(x)` sibling also satisfies the check — a source file with `Foo.spec.tsx` next to it counts as tested even if no `Foo.test.tsx` exists.

### Key Configuration Options

#### Global Options

- **packageManager**: `pnpm` (default), `bun`, `npm`, `yarn`
- **env**: Environment variables passed to all commands
- **reportDir**: Directory for detailed analysis reports (organized by check type)

#### Apps Configuration

Each app requires:

- **path**: Filesystem path to the app
- **filter**: Package manager filter name (for `pnpm --filter`)
- **testCommand** (optional): Custom test script name (default: `test`)
- **nodeMemoryMB** (optional): Memory limit for Node.js processes
- **typecheckFilter** (optional): Per-app typecheck overrides
- **shared** (optional): A change to this app also counts as a change to `sharedPaths` (default: false)

A file that belongs to an app is that app's change only, even when `sharedPaths` covers its folder. So registering a package other apps import, to run its own tests, would stop a change to it from running theirs. Set `shared` on it to get both:

```json
"apps": {
  "web": { "path": "apps/web", "filter": "@myorg/web" },
  "core": { "path": "packages/core", "filter": "@myorg/core", "shared": true }
},
"sharedPaths": ["packages/"]
```

If such a package has no release notes of its own, name the apps that do in `changelog.apps`: its changes then need a fragment from any of those, as other shared changes do.

#### Features

Enable/disable checks with boolean flags. Some checks support extended configuration (see sections below).

#### Type Checking Configuration

```json
"typecheckFilter": {
  "errorCodes": ["TS2589", "TS2742"],
  "excludePaths": ["__tests__/", ".test."],
  "skipLibCheck": true,
  "useBuildMode": false
}
```

- **errorCodes**: TypeScript error codes to filter out globally
- **excludePaths**: File paths to exclude from type checking
- **skipLibCheck**: Skip checking `.d.ts` files (default: true for compatibility)
- **useBuildMode**: Use `tsc -b` instead of `tsc --noEmit` (default: false)
- **useTsgo**: Use `tsgo` (TypeScript 7) instead of `tsc` (default: false)

Filtering decides which errors count, never whether the compiler ran. A type check that was killed, crashed, or failed without naming an error in a file fails the commit as "did not finish".

#### Linting Configuration

```json
"lintFilter": {
  "rules": [],
  "excludePaths": ["__tests__/"],
  "linter": "eslint"
}
```

- **linter**: `eslint` (default) or `oxlint`
- **rules**: ESLint rule names to filter out
- **excludePaths**: Files to exclude from linting

#### Changelog Configuration

```json
"changelog": {
  "mode": "global|per-app|required",
  "globalDir": ".changelog",
  "apps": []
}
```

- **global**: Single `.changelog/` directory at project root, or the one `globalDir` names. A repository that uses [changie](https://changie.dev) sets it to `.changes/unreleased`; `.yaml` fragments count as well as `.txt`
- **per-app**: Each app has its own `.changelog/`, with fallback to global for shared changes
- **required**: Each affected app must have its own changelog (no global fallback)

#### SRP (Single Responsibility Principle) Configuration

```json
"srpConfig": {
  "appPaths": ["apps/portal", "apps/mobile"],
  "excludePaths": ["data-layer/", "providers/"],
  "hideWarnings": false
}
```

- **appPaths**: Limit SRP checks to specific app directories
- **excludePaths**: Paths to exclude from SRP checking
- **hideWarnings**: Don't show warnings, only errors

#### SRP Native Configuration

```json
"srpNativeConfig": {
  "appPaths": ["apps/maps-ios", "apps/maps-android"],
  "excludePaths": [],
  "fileLines": 400,
  "typeBodyLines": 300,
  "funcBodyLines": 60,
  "minTypeBodyLines": 40,
  "oneTypeIgnoreConformances": ["PreviewProvider"],
  "fileLinesOverrides": {}
}
```

- **appPaths**: Limit native SRP checks to these directories (empty = all)
- **excludePaths**: Path substrings to skip. Build artifacts and
  SwiftPM/Pods/Gradle checkouts (`build/`, `build-device/`, `.build/`,
  `DerivedData/`, `SourcePackages/`, `Pods/`, `.gradle/`) are **always**
  excluded on top of this list.
- **swiftExtensions** / **kotlinExtensions**: Override the grammar-by-extension
  mapping (defaults `[".swift"]` / `[".kt", ".kts"]`)
- **fileLines** / **typeBodyLines** / **funcBodyLines**: Line limits (defaults
  400 / 300 / 60)
- **minTypeBodyLines**: Body-size floor for `oneTypePerFile` (default 40) — a
  top-level type only counts toward the one-type-per-file limit if its body is
  at least this many lines
- **oneTypeIgnoreConformances**: Protocols whose conformers are exempt from
  `oneTypePerFile` (default `["PreviewProvider"]`)
- **fileLinesOverrides**: Map of path-substring → per-file line limit
- **enabledRules**: Subset of `fileSize`, `typeBodyLength`, `functionBodyLength`,
  `oneTypePerFile` to run (empty = all four)

#### Test Configuration

```json
"testConfig": {
  "affectedOnly": false,
  "runOnSharedChanges": true,
  "parallel": false,
  "appOverrides": {
    "web": {
      "enabled": true,
      "onlyWhenAffected": true
    }
  }
}
```

- **affectedOnly**: Only run tests for apps with staged changes
- **runOnSharedChanges**: Run all tests when shared paths change (default: true)
- **parallel**: Run every selected app's suite at the same time, so the Tests
  phase lasts as long as the slowest suite instead of the sum of all of them
  (default: false). Applies in compact mode (`reportDir` set), where each
  suite's output goes to its own report file. Verbose mode streams output to
  the terminal and stays sequential. Turn it on only when the machine has the
  cores for every suite at once; suites that time out under load will start
  failing.
- **appOverrides**: Per-app test configuration
  - **enabled**: Override global tests flag for this app
  - **onlyWhenAffected**: Run tests only when this app is affected

## Environment Variables

### Global Environment Variables

Set in the `env` section of config, passed to all commands:

```json
"env": {
  "NODE_OPTIONS": "--max-old-space-size=8192",
  "SOME_API_KEY": "value"
}
```

### Lint-Staged Environment Variables

Set in `lintStagedConfig.env`:

```json
"lintStagedConfig": {
  "env": {
    "COREPACK_ENABLE_STRICT": "0"
  }
}
```

### Pre-commit Specific Variables

- `SKIP_CHANGELOG_CHECK=1` - Skip changelog validation (useful for automated commits)
- `NODE_OPTIONS` - Set Node.js memory limits (e.g., `--max-old-space-size=8192`)

## Exit Codes

- **0** - All checks passed
- **1** - One or more checks failed
  - Check output will show which checks failed
  - Detailed reports written to `--report-dir` if specified

## Example Usage Patterns

### Basic Setup

1. Create `.pre-commit.json`:

```json
{
  "packageManager": "pnpm",
  "apps": {
    "web": {
      "path": "apps/web",
      "filter": "@myorg/web"
    }
  },
  "sharedPaths": ["packages/", "tsconfig.json"],
  "features": {
    "lint": true,
    "typecheck": true,
    "tests": true
  }
}
```

2. Run checks:

```bash
pre-commit
```

### Monorepo with Multiple Apps

```json
{
  "packageManager": "pnpm",
  "apps": {
    "web": {
      "path": "apps/web",
      "filter": "@myorg/web",
      "nodeMemoryMB": 8192
    },
    "mobile": {
      "path": "apps/mobile",
      "filter": "@myorg/mobile"
    },
    "admin": {
      "path": "apps/admin",
      "filter": "@myorg/admin",
      "testCommand": "test:ci"
    }
  },
  "sharedPaths": ["packages/", "infra/"],
  "features": {
    "lint": true,
    "typecheck": true,
    "tests": true,
    "changelog": true,
    "srp": true,
    "frontendStructure": true
  }
}
```

### Skip Tests for Specific App

```json
{
  "features": {
    "tests": true
  },
  "testConfig": {
    "appOverrides": {
      "admin": {
        "enabled": false
      }
    }
  }
}
```

### Run Full Checks on Every Commit

```json
{
  "features": {
    "fullLintOnCommit": true,
    "fullSRPOnCommit": true
  }
}
```

### Generate Analysis Reports

```bash
pre-commit --report-dir ./reports
```

**Every enabled check writes a report** so any failure during a commit is
inspectable. Reports are organized by check type, and each report is a pair:

- `fullreport.txt` — written **always** (pass or fail): the check's complete
  output (summary counts, every section, raw linter/tsc/command output), or a
  `✅ <Check> passed` banner on a clean run.
- `findings.txt` — written **only on failure**: just the blocking, actionable
  items. For lint/typecheck the surviving findings with the raw tool dump and
  filtered-out noise stripped; for SRP the blocking errors only; for
  command-based checks (native build, bundle, convex) the error/failure lines;
  for an e2e suite the tests that failed (Playwright and Maestro), or else the
  build that did, or else the end of its output. Its build's warnings are only in
  the full report, and flaky tests that passed in the end do not count.

Checks with a per-app dimension nest the pair under `<app>/`; aggregate checks
write it flat:

```text
reports/branch-name_timestamp/
  lint/<app>/{findings,fullreport}.txt            - per app
  typecheck/<app>/{findings,fullreport}.txt       - per app
  srp/<app>/{findings,fullreport}.txt             - per app
  console-check/<app>/{findings,fullreport}.txt   - per app
  native-build/<app>/{findings,fullreport}.txt    - per app (+ flat aggregate)
  bundle-check/<app>/{findings,fullreport}.txt    - per app (+ flat aggregate)
  convex-validation/{findings,fullreport}.txt     - flat
  frontend-structure/{findings,fullreport}.txt    - flat
  convex-check/{findings,fullreport}.txt          - flat
  next-image/{findings,fullreport}.txt            - flat
  next-link/{findings,fullreport}.txt             - flat
  test-files/{findings,fullreport}.txt            - flat
  test-coverage/ test-quality/ vitest-assertions/ - flat
  ...
```

Checks **disabled** in `.pre-commit.json` don't run, so they write nothing. The
runner prints a `→ reports/.../<check>/` pointer beneath any failed check.

## Check Details

### Lint & Type Checking

Runs ESLint and TypeScript checks in parallel for all affected apps.

**Filtering**:

- Filter specific TypeScript error codes (TS2589, TS2742 by default)
- Filter specific ESLint rules
- Exclude specific file patterns

**Modes**:

- **Incremental**: Only check staged files (default)
- **Full**: Check entire app (enabled with `fullLintOnCommit`)

In full mode the linter runs `--fix` only on the app's fully staged files and
stages the ones it changed, so the fixes land in the commit. The whole-app pass
that decides the result runs without `--fix`: an autofixable finding in a file
that isn't staged fails the commit and names the file, which is left as it is.
A partially staged file (staged and unstaged changes) is not fixed, since
staging the fix would pull its unstaged changes into the commit; its findings
are reported. `--all-files` fixes nothing.

### Tests

Runs test suites based on configuration.

**Behavior**:

- Defaults to all apps unless `affectedOnly` is true
- Can specify custom test command per app
- Skips shared test runs if no shared paths changed

### SRP (Single Responsibility Principle)

Validates code organization and architecture:

- No direct Convex imports outside data-layer
- Screens/pages have no state management
- Single export per file in CRUD folders
- File size limits (screens: 100 lines, hooks: 150 lines, components: 200 lines)
- Types in dedicated `types/` folders
- No mixed concerns (data fetching + UI + state)

`features.srpStrictOnStaged` makes any violation in a staged file block the commit, also with `warnOnly`; the rest of the repository still only warns. `features.fullSRPOnCommit` checks the whole repository on every commit.

### Native SRP (`srpNative`)

Structural SRP for native source — Swift (iOS) and Kotlin (Android) — using the
same tree-sitter engine as `srp`, in the shared `internal/srpnative` analyzer.
The TypeScript-only `srp` rules (Convex imports, screen state, type-export
location, mixed concerns) do not apply; instead four size/structure rules run:

- `fileSize` — total file lines over the limit (default 400)
- `typeBodyLength` — a single class/struct/enum/actor body over the limit
  (default 300) — the Massive-View-Controller catcher
- `functionBodyLength` — a single function/method body over the limit (default 60)
- `oneTypePerFile` — more than one **substantial** top-level type in a file.
  A type only counts if its body ≥ `minTypeBodyLines` (default 40) and it does
  not conform to an ignored protocol (default `PreviewProvider`), so idiomatic
  co-location (a parent SwiftUI view with small private subviews, grouped
  response DTOs, an Xcode preview struct) is not flagged. Swift extensions and
  nested types never count.

All violations are errors. Scoping is **staged native files only** — there is no
warnOnly/grandfather path. Build artifacts and SwiftPM/Pods/Gradle checkouts are
always excluded on top of `excludePaths`. Configuration lives in
`srpNativeConfig` (see [SRP Native Configuration](#srp-native-configuration)).

### Console Check

Detects `console.log`, `console.warn`, `console.error`, etc.

**Configuration**:

- `consoleAllowed`: File patterns where console statements are permitted (e.g., scripts, CLI)

### Frontend Structure

Validates CRUD folder structure in component directories (create, read, update, delete folders with proper organization).

### Changelog Validation

Enforces changelog entries for commits.

**Modes**:

- **global**: Single `.changelog/` at root
- **per-app**: Each app has `.changelog/`, global fallback for shared changes
- **required**: Each affected app must have changelog (no global fallback)

**Skip temporarily**:

```bash
SKIP_CHANGELOG_CHECK=1 git commit -m "message"
```

### Mock Check

Ensures test files use `__mocks__/` directory for mocks instead of inline `jest.mock()` calls.

### Test Files

Ensures corresponding test files exist for source files.

### Vitest Assertions

Validates that vitest config files have `requireAssertions: true` to prevent empty test suites.

### Go Linting

Runs Go linter on specified paths (golangci-lint by default).

### Convex Validation

Validates Convex backend schema and generates updated type definitions.

### Build Check

Verifies specified apps can build successfully.

### End-to-End Tests

Runs end-to-end suites (Playwright, Maestro, anything with a command) whose
paths contain a staged file. Turn it on with `features.e2e` and list the suites
in `e2eConfig`:

```jsonc
"features": { "e2e": true },
"e2eConfig": {
  // Files under a suite's paths that do not run it. Default: none.
  "ignore": [".changelog/", "*.md", "*.test.*"],
  "suites": [
    {
      "name": "portal",
      // Directories, or files by exact path: a staged file under or equal to one
      // runs the suite; --all-files runs every suite.
      "paths": ["apps/portal/", "packages/", "package.json", "bun.lockb"],
      "dir": "apps/portal",
      "command": "bunx",
      "args": ["playwright", "test", "--project=chromium"],
      "env": { "CI": "true" },
      // Kept in the report when the suite fails, relative to dir.
      "artifacts": ["test-results"],
      "timeoutSeconds": 900 // default 900
    },
    {
      "name": "mobile",
      "paths": ["apps/mobile/", "packages/"],
      "dir": "apps/mobile",
      "command": "bun",
      "args": ["e2e"],
      // Lists what the suite uses under its paths; see "What a suite uses".
      // Default: none, all of it.
      "inputs": ["node", "scripts/suite-inputs.mjs", "mobile"],
      // Only where an iOS simulator exists; skipped elsewhere (e.g. Linux CI).
      "os": ["darwin"],
      "timeoutSeconds": 1800
    }
  ],
  "lockFile": "~/.local/state/claude-hooks/e2e.lock", // default
  "slots": 0, // default 0: one suite at a time
  "parallel": false, // default false: this commit's suites run in turn
  "lockWaitSeconds": 21600, // default 6 hours, for each suite
  "cachePasses": false // default false
}
```

- **One at a time, by default.** Suites usually bind fixed ports (a dev
  server, a local database), so every suite on the machine, in every repo and
  worktree, takes the same lock first and waits for it. Two commits in the
  commit queue's two slots therefore run their suites in turn.
- **Waiting.** Suites that wait for a lock or slot are served first come, first
  served, across every repo and worktree. The wait does not count towards
  `timeoutSeconds`. `lockWaitSeconds`, 6 hours by default and counted for each
  suite, is only a safety net; a suite that reaches it fails and names who held
  the slots. While a suite waits, the log and the dashboard say so: `⏳ End-to-end
  tests mobile waits for an e2e slot, held by sr-245 (portal), crm-reach (web)`.
- **Slots.** A repo whose suites can derive their ports (and simulators, and
  anything else they bind) from a number sets `"slots": N`. Up to N suites
  then run at once: each takes the first free of `e2e-slot-1.lock` to
  `e2e-slot-N.lock` next to `lockFile` and gets that number (1 to N) in
  `E2E_SLOT`. Slot locks are machine-wide too, so slot 2 is held by one run in
  one repo at a time; give every repo that uses slots the same port layout per
  slot, or layouts that never overlap. A suite run by hand has no `E2E_SLOT`;
  treat that as slot 0, the suite's usual ports, which no slotted run uses.
- **Parallel.** With `"parallel": true`, a commit's affected suites all start
  at once instead of one after another, so the check lasts as long as the
  slowest suite rather than the sum of them. Each suite still takes its own
  slot, so set `slots` to at least the number of suites one commit can run
  (times the commit queue's parallel commits, for full overlap); a suite that
  finds no free slot waits for one. Every
  suite runs to its end even when another fails, and failures are reported in
  config order. Turn it on only when the suites' ports, simulators and build
  outputs are all per slot, and the machine has the cores for them at once.
- **Start after.** `"startAfter": ["tests", "convexValidation"]` (feature
  names) holds the e2e check back until those checks have finished, pass or
  fail, so browsers and emulators do not compete with unit tests and
  validation for CPU (a saturated runner timed out `page.goto` in Playwright
  suites that pass alone). Only checks running in this invocation are waited
  for: a feature that is off, `--skip`ped or not affected never blocks. The
  log says what e2e waits for (`⏸ End-to-end tests start after: ...`), and the
  step starts when the wait ends. `--check e2e` starts at once. A name that
  is not a feature, or `e2e` itself, fails at config load.
- **Suite order.** Under `parallel`, a suite with `"startAfter": ["portal"]`
  (suite names) waits for those suites to finish, pass or fail, before it
  takes a slot. Use it when two suites are too heavy for the machine at once,
  such as an Android Gradle build and APK install alongside a Playwright run:
  the rest of the suites still overlap. It may name only suites listed before
  it in `suites`, which keeps the order acyclic and matches sequential runs.
  A named suite that is not running in this invocation (not affected, another
  OS, outside `--e2e-suites`) is not waited for. The log says
  `⏸ End-to-end tests <suite> starts after: ...`.
- **Order per system.** `"startAfterOn": {"linux": []}` on a suite replaces, on
  that system (`runtime.GOOS`), both its own `startAfter` and the config's: with
  an empty list the suite starts at once, while the others keep waiting. It may
  also name suites listed before it and checks (`["portal", "tests"]`). Use it
  where two suites do not compete, such as a Linux runner whose Android emulator
  is on another machine, and leave the order as it is on a Mac that runs them
  all. It needs `parallel`. Only `convex.stageGenerated` still comes first: a
  suite never starts before the files its pass is recorded for are staged.
- **End on failure.** With `"endOnFailure": true`, a check that blocks the commit
  ends the running suites as it fails, and none starts after it: their result
  could not change the commit's. Each shows as `ended: <check> failed`, neither
  passed nor failed, with no findings, and records no pass; the run fails for
  the check that failed. A suite that fails ends nothing, since what the others
  find is still of use, and neither does a check in `warningChecks` or a run whose
  checks are all being skipped. Suites of the same run on another machine end too,
  where the hook runs `commit-queue worker sync-control` beside the remote checks;
  the part whose suites ended there exits non-zero.
  Off by default.
- **Ignored files.** `ignore` lists files that do not run a suite although they
  are under its `paths`, such as release notes, docs and unit tests. The list in
  `e2eConfig` applies to every suite, and a suite's own `ignore` adds to it. A
  pattern without a slash is a file name in any directory (`*.md`), `name/` is a
  directory of that name anywhere, and one with a slash inside is a path from
  the repository's root (`packages/api/docs/`, `docs/*.txt`); `**` is not
  supported. A file that `paths` lists by its own path always counts, so list
  one there if the suite reads it. Never ignore the suite's own specs or flows.
  Ignored files are left out of the pass cache too, so a commit that changes
  only those keeps the pass of the commit before it, for CI as well.
- **What a suite uses.** `paths` can only name folders, so a suite that shares a
  package with other apps runs for every change to it. `inputs` is a command that
  looks closer: `"inputs": ["node", "scripts/suite-inputs.mjs", "mobile"]`. It
  runs from the repository's root with a git tree as its last argument, and prints
  what the suite tests in that tree, `<name>\t<digest>` per line. A name is a file,
  or `<file>#<part>` for a part of one, such as one export. When a staged file is
  under the suite's `paths`, pre-commit runs it for `HEAD` and for what is staged,
  and the suite runs only if the two lists differ. Its recorded passes then go by
  the list too, so one list decides both. The command must read the tree
  (`git ls-tree`, `git cat-file`), not the working copy, and exit non-zero for
  anything it cannot follow: whenever it fails, prints nothing or takes over 3
  minutes, the suite goes by its `paths` and the log says why. Suites with the
  same command share one run of it. The suite is skipped for what the command
  leaves out, so when in doubt it must list more, not less.
- **Why a suite runs.** The check first prints a line for each suite, such as
  `ℹ End-to-end tests mobile runs for: apps/mobile (6 files), packages/backend (9 files); 3 ignored`,
  or `does not run: no matching files`. The commit queue dashboard shows it on
  the suite's step, and before the suite starts too. For a suite with `inputs` it
  also counts the changed files the suite does not use (`packages/backend (1 file);
  4 not used by it, 3 ignored`) and names the first few inputs that changed. One
  that does not run (`it uses nothing changed in packages/backend (3 files)`) says
  so as the run starts, and the dashboard takes it off the list.
- **Label.** `"label": "iOS"` is what the log and the commit queue dashboard show
  for a suite instead of its `name` (`End-to-end tests iOS` for the suite
  `mobile`). The name stays its identity: passes, GitHub statuses, `startAfter`,
  skips, report folders and past timings go by it, so a label can be added or
  changed at any time.
- **Group.** `"group": "mobile"` puts suites together, such as an iOS and an
  Android one. The commit queue dashboard skips a group in one click, and calls it
  by its name when all of it is skipped. It changes nothing about how suites run.
- **On demand.** A suite with `"onDemand": true` runs in no commit unless someone
  asks for it: with `--with-e2e <name>[,<name>…]`, or through the commit queue
  (`commit-queue with-e2e`, or its dashboard). Then it runs whatever the commit
  changed, and even if it passed before on the same content. A request counts until
  the e2e check ends, and a suite asked for while others run starts after them.
  When the check ends the log says of each that nobody asked for:
  `ℹ End-to-end tests mobile does not run: it runs only when someone asks for it`.
  `--e2e-suites` alone only limits a commit's suites and asks for none, but with
  `--all-files` it runs the ones it names. A `pre-commit` from before this setting
  ignores it and goes by `paths`.
- **OS.** A suite with `os` runs only on those `runtime.GOOS` values and is
  skipped silently elsewhere, so a simulator suite can share a config with
  Linux CI.
- **Timeout.** Past `timeoutSeconds` the suite's whole process group is
  killed, so servers it started do not outlive it. The suite's status line, the
  end of the log and its report then say so before anything else, with how far it
  got: `timed out after 30m (limit timeoutSeconds): 12 tests passed, none failed`.
- **Build limit.** A first build without a cache can take most of `timeoutSeconds`
  and leave the tests too little. `"buildTimeoutSeconds": 1800` gives the build a
  limit of its own: the suite creates the file named in `E2E_BUILD_DONE` once it
  is built, and `timeoutSeconds` counts from then on. The two together are the
  most the suite can take. A suite that sets it must create the file, or it is
  ended when the build limit is up. Without the setting, `timeoutSeconds` covers
  the build too.
- **Waiting for something shared.** A suite that waits for something other runs
  use too, such as a machine's only emulator, creates the file named in
  `E2E_WAITING` when it starts to wait and deletes it when its turn comes. That
  time counts towards neither `timeoutSeconds` nor `buildTimeoutSeconds`, up to
  `lockWaitSeconds` in all.
- **Git.** A suite does not get the variables with which git ties a hook to the
  commit's repository and index (`git rev-parse --local-env-vars`). In the
  repository's folder git finds both by itself; elsewhere, as when `pod install`
  downloads a library, it must not write to them. As a last check, pre-commit
  refuses the commit when, after the checks, files are gone from the index that
  are still on disk, or files are staged that are not.
- **Reports.** `<reportDir>/e2e/<suite>/fullreport.txt`, plus `findings.txt`
  when the suite fails.
- **Artifacts.** When a suite fails, each `artifacts` path (a file or folder
  relative to `dir`, such as Playwright's `test-results`) is copied into
  `<reportDir>/e2e/<suite>/artifacts/`, up to 200 MB per suite, so the
  screenshots of that run survive the next one. The commit queue dashboard
  shows them under the run's Reports.
- **Pass cache.** With `"cachePasses": true`, a suite that already passed on
  this machine with the same config and the same staged content under its
  `paths` is skipped, and shows as skipped on the dashboard. That covers a
  commit retried after another check failed, a message-only amend, and a
  rebase that left the suite's paths alone, in any worktree. Passes live in
  `e2e-passes/` next to `lockFile` for 30 days. A suite that depends on
  something outside its `paths` (a simulator image, a global tool) can pass
  on stale inputs, so list everything it reads. Passes are recorded with or
  without `cachePasses` (it only decides whether they skip a suite), and
  `--all-files` never uses or records one.
- **Changed files.** Each suite gets `E2E_CHANGED_FILES`, the path of a file
  listing the staged files, one per line, so it can pick the specs or flows
  they affect. It is unset under `--all-files`: run everything.
- **Steps.** Each suite gets its own start and status line, named
  `End-to-end tests <suite>`, so the commit-queue dashboard shows `web` and
  `android` as separate lines (and bars, and p95s) under `End-to-end tests`,
  as it shows `Tests web` under `Tests`. A suite's line starts once it holds
  the lock or a slot, so its time is its run, not its wait.
- **CI.** Run it as its own job with `--check e2e`, and add `e2e` to the
  `--skip` list of the job that runs everything else.
- **Skipping CI after a local pass.** From a `pre-push` hook,
  `pre-commit --publish-e2e-passes "$1" --remote-url "$2" [--e2e-suites portal]`
  posts a `local-e2e/<suite>` success commit status on each pushed commit
  whose content has a recorded pass for that suite (the same key as the pass
  cache), and a CI job can skip its run when the pull request's head commit
  has it. GitHub only takes a status for a commit it has, and `pre-push` runs
  before the push, so for a new commit it first pushes it to
  `refs/local-e2e/<sha>`, posts, and deletes that ref: the status is in place
  before the branch moves and the pull request workflow starts. It posts
  through `gh api`, reads the hook's stdin, ignores non-GitHub remotes, and
  does nothing under `CI` or `CLAUDE_CODE_REMOTE` (cloud sessions), so those
  pushes always get the CI run. It never fails the push.
- **One suite.** `--check e2e --e2e-suites mobile` (comma-separated names)
  runs only those suites, through the same lock, slots and pass cache, so a
  CI job on a self-hosted machine waits for local runs instead of colliding
  with them on shared ports. An unknown name is an error.

### Oracles

Runs oracle test suites: property tests that judge code against a law or a
model instead of examples (TanStack Oracles, fast-check, anything with a
command). They get a check of their own because they run under their own
config, and a broken law should not read as a failed unit test. Turn it on
with `features.oracles` and list the suites in `oraclesConfig`:

```jsonc
"features": { "oracles": true },
"oraclesConfig": {
  "suites": [
    {
      "name": "backend",
      // Directories, or files by exact path: a staged file under or equal to one
      // runs the suite; --all-files runs every suite.
      "paths": ["packages/backend/", "bun.lockb"],
      "dir": "packages/backend",
      "command": "bun",
      "args": ["run", "test:oracles"],
      "env": { "ORACLE_SEED": "20261204" }, // over the global env
      "timeoutSeconds": 300 // default 600
    }
  ]
}
```

- **Pin the seed.** Property runners draw new random cases on each run unless
  told otherwise, and then a commit can fail on a case that has nothing to do
  with it. Set the runner's seed in `env` (`ORACLE_SEED` for TanStack
  Oracles). Run the random campaigns somewhere that does not block commits.
- **Keep them out of Tests.** `tests` runs each app's own test script, so the
  oracle files must not match that runner's `include`.
- **Steps.** The check is the `Oracles` line, and each suite has its own
  `Oracles <suite>` line under it, in the output and on the commit-queue
  dashboard. With no staged file under any suite's paths the `Oracles` line
  says `skipped`. Suites run one after another; one failing does not stop the
  next. A failure is never retried.
- **Timeout.** Past `timeoutSeconds` the suite's whole process group is
  killed, and the suite fails.
- **Reports.** `<reportDir>/oracles/<suite>/fullreport.txt`, plus
  `findings.txt` when the suite fails.
- **Config errors.** With the feature on, no suites, a suite without `name`,
  `paths` or `command`, or two suites with one name fail at config load, so
  the check cannot pass by running nothing.
- **Skipping.** There is no skip of its own, only what every check has:
  `--skip oracles`, and `commit-queue skip <run> Oracles` or the step's skip
  button on the dashboard, which end a running suite too.
- **CI.** Run it as its own job with `--check oracles`, and add `oracles` to
  the `--skip` list of the job that runs everything else.
- **Rolling it out.** A `pre-commit` older than this check ignores the feature
  and runs no oracles, but refuses `--skip oracles`. Update every machine's
  binary before turning the feature on.

## Parallel Execution

The tool runs checks in parallel for performance:

- Multiple apps' lint/typecheck run concurrently
- Tests for different apps run concurrently
- Independent checks run simultaneously

On a machine with 4 CPUs or fewer the heavy ones take turns instead, because together they run past their time limits and out of memory: the apps' type checks run one at a time, `tsgo` with `--checkers 1`; the oracles start after the unit tests; and the end-to-end suites also wait for the type checks and the oracles.

Reports are written sequentially after all jobs complete to avoid race conditions.

## Output

### During Execution

```bash
Running pre-commit checks...

Detected 2 changed file(s) in web app
Detected 1 changed file(s) in mobile app

================================
  LINT & TYPE CHECKING (PARALLEL)
================================

Running checks on 2 app(s) in parallel...

🔍 Running incremental checks for web (5 files)...
   ✓ web passed typecheck
   ✓ web passed lint
✅ web passed all checks

🔍 Running incremental checks for mobile (3 files)...
   ✓ mobile passed typecheck
   ✓ mobile passed lint
✅ mobile passed all checks

================================
  ALL PRE-COMMIT CHECKS PASSED!
================================
```

### On Failure

```text
❌ Found 2 lint error(s)

apps/web/src/Button.tsx
  5:10  error  'unused'  @typescript-eslint/no-unused-vars
  15:5  error  Unexpected any  @typescript-eslint/no-explicit-any

================================
  PRE-COMMIT CHECKS FAILED
================================

Fix the errors above and try again
```

## Performance Optimization

### Tips for Faster Checks

1. **Use incremental checking** (default):
   - Only processes staged files instead of entire app
   - Set `fullLintOnCommit: false`

2. **Configure type checking**:
   - Set `skipLibCheck: true` to skip `.d.ts` file checks
   - Use `useBuildMode: true` only when needed

3. **Memory settings**:
   - Set `nodeMemoryMB` per app if experiencing out-of-memory
   - Example: `"nodeMemoryMB": 8192` for 8GB limit

4. **Run specific checks**:
   - Use `--check` flag to test individual checks during development
   - Example: `pre-commit --check typecheck`

## Troubleshooting

### "pnpm not found"

Make sure pnpm (or your configured package manager) is in your PATH.

### Lint/typecheck timeouts

Set memory limits in config:

```json
{
  "env": {
    "NODE_OPTIONS": "--max-old-space-size=8192"
  }
}
```

Or per-app:

```json
{
  "apps": {
    "web": {
      "path": "apps/web",
      "nodeMemoryMB": 8192
    }
  }
}
```

### Tests skipped unexpectedly

Check your test configuration:

- Is `tests` feature enabled?
- If `affectedOnly: true`, is the app actually affected by staged changes?
- Check per-app overrides in `testConfig.appOverrides`

### Changelog check failing

Make sure:

- Changelog mode is correctly configured
- Changelog directory exists (`.changelog/` by default)
- Fragment files have `.txt` extension

## Integration with Git Hooks

Install as a pre-commit hook:

```bash
# Copy to .git/hooks/
cp pre-commit .git/hooks/pre-commit
chmod +x .git/hooks/pre-commit
```

Or use a Git hooks manager like `husky`:

```bash
npx husky add .husky/pre-commit "pre-commit"
```

## Related Tools

- **changelog-add**: Add changelog fragments (used with changelog feature)
- **lint-staged**: Automatic code formatting (runs before pre-commit checks)
- **eslint**: JavaScript/TypeScript linting
- **tsc**: TypeScript type checking
- **vitest**: JavaScript test runner
- **pnpm**: Package manager (supports `--filter` for monorepos)
