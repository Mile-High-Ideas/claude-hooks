# commit-queue

Runs `git commit` through a queue so that at most N pre-commit suites run on
a machine at once, and serves waiting commits in the order they arrived,
unless someone reorders the line.

It exists for machines where several agents commit in parallel worktrees. A
full pre-commit suite (lint, typecheck, every app's tests) can occupy most of
a large machine's CPU; running five at once makes all five slow and flaky.

## Usage

```bash
# Queue a commit. Start it detached so it outlives the agent that queued it.
nohup commit-queue run issue-12 "$PWD" -F /tmp/msg.txt >/dev/null 2>&1 &

# Block until a run in this repo finishes; prints "<name>: <exit code>".
commit-queue wait

# Who holds a slot, and who is waiting, in the order they will be served.
commit-queue status
commit-queue status --json

# The version this binary was built as; status prints it too.
commit-queue version

# Hold a slot for work that is not one git commit, then free it.
commit-queue acquire verify-12          # owner: the calling shell
commit-queue acquire verify-12 --pid $$ # or any long-lived process
commit-queue release verify-12
```

`run <name> <worktree> <git commit args...>` writes
`<state>/runs/<repo>/<name>.log` (everything) and then `<name>.exit` (git's
exit code). The exit file is written last, through a rename, so its presence
means the log is complete. A message file (`-F`) that is missing or empty is
refused before the run is queued, and the run keeps its own copy of one until
the commit is over, so a temporary file may go in the meantime. Names may contain letters, digits, `.`, `_` and
`-`, and must be unique among the repo's live runs.

## Making agents use the queue

`commit-queue require` is a commit hook gate. In an AI agent's shell (Claude Code sets `CLAUDECODE=1`, other agents `AI_AGENT`) it refuses any commit that did not come through `commit-queue run`. A person's own terminal has neither variable, so their commits pass.

`run` makes its commit with `COMMIT_QUEUE_RUN=<name>` set. Setting that by hand does not help: `require` accepts it only when `<name>` holds a slot for this repo through a runner that is still alive. `commit-queue holds <name>` is that check on its own (exit 0 or 1).

Wire it first in `pre-commit`, so a refused commit costs no suite time, and in `pre-merge-commit`, because a merge that `git merge` concludes by itself skips `pre-commit`:

```bash
# .husky/pre-commit and .husky/pre-merge-commit
commit-queue require || exit 1
```

An agent that needs a merge commit runs `git merge --no-commit <ref>`, resolves and stages, then finishes it through `commit-queue run`.

## Taking charge of the line

Every action here works from the CLI (run it in the repo's checkout or a
worktree of it) and from the dashboard, and both call the same code.

```bash
commit-queue bump issue-12            # make a waiting run next
commit-queue move issue-12 3          # put it at #3 (1 is next)
commit-queue stop issue-12            # abort a running commit, or leave the line
commit-queue requeue issue-12         # abort a running commit and put it back at #2
commit-queue requeue issue-12 1       # ... or at any position; it reruns when served
commit-queue swap issue-12 hotfix-3   # hotfix-3 takes issue-12's slot; issue-12 goes to #2
commit-queue skip issue-12 "Tests mobile" "End-to-end tests"
commit-queue skip issue-12 --all        # let it commit without its remaining checks
commit-queue with-e2e issue-12 mobile,mobile-android   # run these e2e suites, whatever it changes
commit-queue pause issue-12           # freeze a running commit's checks; it keeps its slot
commit-queue resume issue-12          # let it go on from where it stopped
```

- **Reorder.** A waiter's place comes from its ticket's `queuedAt`, which
  every waiter sorts by, older binaries included. A reorder hands the
  existing values out again in the new order, and `enqueuedAt` keeps each
  run's real arrival, so wait times stay true.
- **Stop.** The runner gets SIGTERM. It ends the commit with every process
  under it (SIGTERM, then SIGKILL after 20s), so a check's servers and workers
  do not outlive it, frees the slot and writes exit code 130. Only a
  `commit-queue` process is signalled: a slot taken with `acquire` belongs
  to a shell, and is refused (use `release`). The request is in the run's
  control file (`stopAt`, `stopBy`) before the signal is sent: the dashboard
  shows the run as stopping from it, and the log says from where and when it was
  asked.
- **Requeue and swap.** As stop, but the runner goes back in line and runs
  the commit again from the start when served. The log shows
  `[run-commit] requeued: back in line at #N`, and the dashboard starts the
  run's card over. A runner older than this feature just stops.
  When no other waiter could take its place (the line is empty, or everyone in
  it is on hold or pinned to another, busy target), the run would start over at
  once and only lose its progress. It goes back in line **on hold** instead: it
  is passed over, holds nobody up, and runs once someone resumes it with
  **Resume** on its row or `commit-queue resume <name>`. `status` says so on its
  line, and `commit-queue wait` prints it once.
- **Skip.** Steps are matched by the names on the dashboard: `Tests mobile`,
  or a group, `Tests`, for every step under it. A step that has not started
  prints as skipped and never runs. A running one is ended and reported as
  skipped, not failed: tests, oracles, e2e suites, lint, typecheck, builds and
  every other check that only reads. A step that writes files of the
  repository (Formatting, Tiers gen, Lingui extract, lint's autofix of staged
  files, Convex validation) can only be skipped before it starts, since ending
  it halfway would leave them half written. The CLI refuses an agent's shell
  (`CLAUDECODE` or `AI_AGENT` set), as `commit-queue require` does: skipping
  a check is the person's call.
- **Skip all checks.** `commit-queue skip <name> --all`, or **Skip all
  checks** on the dashboard (which asks for a second click), lets a commit
  through as git's `--no-verify` does. The run exits with git's own result, so
  `wait` prints `<name>: 0` for a commit that was made, and the dashboard shows
  a success marked **checks skipped**, in the history too. An agent's shell is
  refused, as with every skip.
  - A **waiting** run commits what is staged at once, without waiting for a
    slot. No check runs: nothing is formatted or generated.
  - A **running** one starts no further step and ends every running check that
    only reads, as a skip of each does. One that writes files, such as a
    formatter, finishes, so nothing is left half written; its result no longer
    matters, and the dashboard marks it **finishing, can't be interrupted**. A step that had failed stays failed in the timeline but does not
    block the commit. A skipped or ended suite records no pass.
  - A hook's checks outside `pre-commit` cannot be skipped. They run on, and if
    the hook fails, the runner makes the commit with `--no-verify` from what was
    staged when the checks began, unless HEAD has moved. The same happens when
    the hook's `pre-commit` is older than this feature.
  - On a worker, the request travels as every mid-run skip does (see "Remote
    worker pool"), so it needs a hook that keeps the worker's control file
    current; without one the button is disabled and says so. Asked before the
    worker has started, it is kept, and applies as the checks there start.
  - A run queued by an older `commit-queue`, and a slot held with `acquire`,
    refuse it.
- **Run e2e on demand.** A suite with `"onDemand": true` in `e2eConfig.suites`
  runs in no commit unless someone asks for it. The dashboard has a button for
  each, such as **Run iOS e2e**, and one for a group with more than one (**Run
  mobile e2e**). `commit-queue with-e2e <name> <suite>[,<suite>]` asks the same,
  by the suites' names in the config, and `commit-queue run --with-e2e
  <suite>[,<suite>] <name> ...` from the start; both take any suite of the config,
  and an agent may use them, since they only add checks. A suite that was asked for
  runs whatever the commit changed, also when it passed before on the same content.
  The run is marked **iOS e2e asked for**, in the history too, and `status` says so.

  A waiting run can take a request back (**Don't run iOS e2e**, or `with-e2e
  --undo`). A running one takes requests until its e2e check is over: a suite asked
  for while others run starts after them. After that the button is disabled and
  `with-e2e` refuses, both saying why; put the run back in line and ask while it
  waits. A request that arrives just as the check ends is marked **asked too late**.
  In a run split over two machines each part closes for its own suites, and a part
  with nothing else to run closes as it starts. A run whose e2e is skipped refuses a
  request until that is taken back, and a skip of the suite wins over a request.

  A hook that runs checks on a worker forwards `COMMIT_QUEUE_WITH_E2E` there, as it
  does `COMMIT_QUEUE_SKIP`. A request made mid-run travels as a mid-run skip does.
  The worker's `pre-commit` must know on-demand suites: an older one runs them by
  their `paths`. `pre-commit -h` lists `-with-e2e` when it does.
- **Skip e2e.** Every waiting run of a repo whose `.pre-commit.json` turns on
  `features.e2e` has a **Skip e2e** toggle (**Run e2e** takes it back), and `commit-queue run --skip-e2e <name> ...` asks the same
  from the start; an agent's shell is refused it, as with `skip`. It skips
  the `End-to-end tests` group, so no e2e pass is recorded for the commit's
  content and no `local-e2e/<suite>` status is posted for it: e2e runs on the
  release commit / merge to main instead. The run's log says
  `[run-commit] skipping on request: End-to-end tests`, and the dashboard
  marks the run **e2e skipped**, in the history too.

  The mark names what is skipped: **portal e2e skipped** for one suite,
  **mobile e2e skipped** for all suites of a group that apply to the commit, and
  **e2e skipped** only for all that apply. Its hover text lists the suites, and
  `commit-queue status` says the same. A suite that had finished does not count
  as skipped.

  Suites with the same `"group"` in `e2eConfig.suites` get a button of their own,
  such as **Skip mobile e2e tests**, while one of them is left to skip. It asks the
  same as the skip button of each suite; on a waiting run it can be taken back. A
  branch whose config has no `label` or `group` for a suite gets them from the
  repository's default branch, as last fetched.

  A running run gets the toggle too, until its e2e is over. A suite not yet
  started never starts (also one still waiting for the e2e lock). A running
  one gets SIGTERM with everything it started, then SIGKILL after 20s, which
  gives its teardown time to stop the servers it started. It is reported as
  skipped, not failed, records no pass, and the commit goes on with its other
  checks. A suite that already finished keeps its result. On a run whose
  checks went to a remote worker this needs the hook to keep the remote
  checks' control file current (`liveSkips` below). Without that, the remote
  checks have only the skip list the commit started with, so the toggle and
  the step skip buttons are offered only for the checks on this machine.

- **Pause and resume.** Pause is for a machine that is too busy: it freezes a
  running commit's checks where they are, so their CPU goes to the other runs,
  and it keeps its slot, so nothing new starts in its place and adds the load
  back. Within a second or two pre-commit sends SIGSTOP to every process under
  it (test runners, their workers, servers an e2e suite started), parents
  first, and again each second for any that start later, and a step that has
  not started waits. The log says
  `⏸ paused on request (commit-queue pause): N process(es) frozen`. Resume
  sends SIGCONT and logs `▶ resumed after <time> paused`. Paused time is left
  out of the e2e suite timeout and the e2e lock wait. A test runner's own
  timeouts count wall-clock time, so a test in flight when the run was paused
  usually fails once it resumes: a test or e2e suite that a pause froze and
  that then fails is run again once, and only that second run counts. Only a
  running commit can be paused (a waiting one has nothing to freeze; move it
  instead), and an agent's shell may pause and resume, since neither skips a
  check. Stop, requeue and skip still work on a paused run: what they signal
  is continued first, so it can act on SIGTERM. On a worker this needs the
  same control-file copy as a mid-run skip (`liveSkips`); without it the
  dashboard shows Pause disabled for that run, with the reason. On Windows nothing is frozen, and a
  pause only holds back steps that have not started.

What "every process under it" means, for a stop, a requeue, a swap, a skip and
a suite's timeout:

- Descent decides, never a process name: the commit (or the step), its children,
  theirs, and so on, also those in a process group or session of their own.
- So do the process groups made in that tree: a process whose parent has ended
  is no longer below the run, but is still in the group it was started in.
- The tree is frozen while it is read, so nothing in it is missed. A process
  is signalled again only if it is still the same one, by its start time.
- A process that has left both is not touched: its parent ended and it leads a
  session of its own. Shared daemons (adb, watchman, Gradle) do that on purpose.
  A suite that starts something to outlive it, such as an emulator the next run
  reuses, must start it that way too, or it ends with the run.
- When a test or e2e suite ends by itself, what it left in its own process group
  is ended too, such as the helper of a database it closed.
- pre-commit starts nothing new once it is being stopped, so a suite the stop
  ended is not started again by its retry.

If the runner itself dies (a crash, a SIGKILL, a closed terminal), nothing is
left to end its commit, and the queue gives its slot to the next run. That run
ends the dead runner's commit the same way before its own checks start, from the
note each runner keeps in `<state>/commits/`, and its log says
`the runner of <name> is gone`. It does so only when the runner's process is
certainly gone and the commit's is certainly the one noted, by process id and
start time; when it cannot tell, it leaves both alone. With no next run, the commit goes on to its end.

On a worker, sshd sends a run nothing when the connection closes, so the run
used to go on for a commit that was over. `worker_acquire_slot` now starts
`commit-queue worker end-with`, which watches the connection and ends the run
when it closes. This needs a `commit-queue` on the worker that has the command;
with an older one the run goes on as before.

Windows has none of this: there a stop or a skip ends only the process the queue
or `pre-commit` started, not what that started, and a dead runner's commit is
left to end by itself.

These requests travel in `<state>/control/<repo>/<name>.json`. The runner
passes its path to the hooks as `COMMIT_QUEUE_CONTROL`, and removes it when
the run ends. When the commit starts, the runner also sets
`COMMIT_QUEUE_SKIP` to the skip list at that moment (comma-separated step
names), and `COMMIT_QUEUE_WITH_E2E` to the e2e suites it was asked to run.
pre-commit honors these. A hook that runs checks on another machine
forwards both variables there, since the control file stays here.

A stopped or requeued commit can leave the worktree as its checks left it,
for example half-formatted if the formatter was cut off; a requeued run
formats again, but after a plain stop check the worktree's status before
committing again.

The runner also gives the hooks `COMMIT_QUEUE_STEPS_FILE`
(`<state>/runs/<repo>/<name>.steps`), where `pre-commit` adds each step's start
and result as they happen, besides printing them. A hook that runs part of its
checks beside another part, such as this machine's e2e suites beside a worker's
checks, may print that part only at the end; the dashboard shows those steps
from this file meanwhile. Hooks need no change for it. The file goes when the run
ends, by when the log has every step.

## Where a run's checks ran

A pre-commit hook that can run its checks somewhere other than this machine
(such as a remote runner VM) can say where each run went. The runner gives
the hooks the path as `COMMIT_QUEUE_WHERE_FILE`
(`<state>/runs/<repo>/<name>.where.json`) and deletes any file left there by
an earlier run of the same name before it starts. The hook writes it once,
early in the run:

```json
{"location":"remote","runner":"tower-ci","label":"Tower","reason":"auto: probe ok",
 "macChecks":["Changelog","Formatting","End-to-end tests mobile","End-to-end tests mobile-android"]}
```

- `location`: `remote` or `local`
- `runner`: the remote machine's name; empty when local
- `label`: what the dashboard and `status` show, such as `Tower` or `Local`
  (falls back to the location when empty)
- `reason`: why the hook chose it, such as `auto: tower-ci unreachable` or
  `forced: PRECOMMIT_MODE=remote`
- `macChecks` (optional): in a remote run, the checks that still ran on this
  machine, named exactly as the run log's step lines name them (`✅ Changelog
  (21:09:20, 0ms)` is `Changelog`). Every other check of a remote run ran on
  the runner. A value that is not a list of strings is ignored, and the rest
  of the file still counts.
- `liveSkips` (optional): `true` when the remote checks read skips asked
  while the run goes on. The hook does this by giving them a control file
  of their own on the worker and keeping it a copy of this run's (see below).
  It can say so only once the worker is up. Until then the dashboard goes by
  the repository's last run that reached a worker: when that one had it, or
  there is none, the skip and pause buttons are there from the start, and what
  is asked early is kept and shows **will skip when checks start**. When the
  hook passes no skips, the dashboard offers a mid-run skip only for
  `macChecks`, and shows Skip e2e, Skip all checks and Pause disabled, with the
  reason as their tooltip.

A run that started with no file, or with one that does not parse, ran on this
machine: worktrees without remote mode, other repos and runs from before the
file existed all show `Local`, with the tooltip "no location recorded: ran on
this Mac", and carry `"assumed": true` in the JSON. A run still waiting for
its first slot has run nowhere yet and shows no location; a requeued one shows
where it ran last time.

Where it shows:

- Dashboard: a badge next to the run's name on running cards, slots taken
  with `commit-queue acquire`, the waiting line, abandoned runs, Recently
  finished, Slowest runs and the Reports viewer (purple for remote, teal for
  local, outlined when assumed). The reason, runner and `macChecks` are its
  tooltip.
- Per check, in a remote run: each row of the timeline and each check in the
  running card (pending ones too) is marked `Local` or `Tower`. A group whose
  parts are split, such as `End-to-end tests` when `macChecks` lists
  `End-to-end tests mobile`, is marked `Local + Tower`. Setup and finish carry
  no mark. A local run's badge already says where every check ran.
- `commit-queue status` ends each run's line with `[Tower]` or `[Local]`, and
  `status --json` gives each held slot and waiter a `where` object (`null` for
  a waiter that has not run).
- `history.jsonl` stores each finished run's `where` and each step's `where`
  (`{"location":"local"|"remote"|"mixed","label":"..."}`), so the history and
  statistics keep it after the logs are gone.

## Runs in cloud sessions

A cloud session (Claude Code on the web) commits in its own container, with a
queue of its own. The dashboard on your machine can show those runs, in a
**Cloud** section: the current step, the timeline, the end of the log, the
result and a link to the session. It can only watch them. Their report files
stay in the session, and they count in neither the slots nor the statistics.

The session cannot reach your machine, nor your machine the session, so a
machine that is always on holds an inbox between them:

```text
cloud session  --https-->  inbox  --ssh-->  dashboard
```

1. **On the inbox's machine**, keep this running:

   ```bash
   commit-queue inbox serve --host 0.0.0.0 --port 4181 --from 192.0.2.10
   ```

   Put it behind something that checks who sends, such as a Cloudflare Tunnel
   with an Access service token: the inbox itself only looks at the address a
   report comes from. `--from` names the proxy's address, and without it the
   inbox takes nothing from other machines. Reports can only be added over
   HTTP, never read. It keeps the newest 100 runs, for 48 hours, in
   `~/.local/state/claude-hooks/cloud-inbox` (`--dir` for another folder).
2. **In the cloud environment**, set `COMMIT_QUEUE_INBOX` to the inbox's
   address, such as `https://inbox.example.com`. `commit-queue run` then sends
   the run every 3 seconds, with the last 64 KB of its log, and once more when
   it ends. The proxy's token belongs in the environment's network secrets,
   which add it to each request; `commit-queue` never sees it. A run goes on as
   usual when the inbox does not answer, and its log says so once.
3. **On the dashboard's machine**, name the inbox's ssh host in
   `~/.config/claude-hooks/workers.json`:

   ```json
   { "cloudInbox": "tower-ci", "workers": [] }
   ```

   The dashboard reads the inbox with `ssh <host> commit-queue inbox follow`,
   and connects again by itself after a sleep or a lost connection.

A run whose session has not reported for 45 seconds shows as **lost contact**:
the session ended, or lost its network. The section shows the last 24 hours, and
is not there without a `cloudInbox`.

## Remote worker pool

Several repositories on this machine can send their pre-commit checks to the
same remote machines (workers). The pool is one machine-wide file,
`~/.config/claude-hooks/workers.json` (`$XDG_CONFIG_HOME/claude-hooks/…`, or
`CLAUDE_HOOKS_WORKERS` for another path):

```json
{
  "localLabel": "M4",
  "workers": [
    { "name": "tower-ci", "host": "tower-ci", "label": "Tower", "slots": 2,
      "os": "linux", "capabilities": ["android-e2e"] },
    { "name": "m1-ci", "host": "m1-ci", "label": "M1", "slots": 2,
      "os": "macos", "capabilities": ["ios-e2e"] },
    { "name": "pi", "host": "pi-ci", "label": "Pi", "slots": 1,
      "os": "linux", "capabilities": ["light"], "enabled": false }
  ]
}
```

- `host`: the ssh destination, usually an `~/.ssh/config` alias. Probes and
  runs use `ssh -o BatchMode=yes`, so the key must work without a prompt.
- `slots`: how many runs it takes at once, **from every repository
  together**.
- `os` (`linux` or `macos`) counts as a capability. The others are free-form:
  a repository asks for what its run needs (`android-e2e`, `ios-e2e`, or
  `light` for a machine that should only take light checks).
- `root` (default `precommit`, relative to the worker's home): the worker's
  slot locks are `<root>/slot-<n>.lock` and each repository's checkout for a
  slot is `<root>/slot-<n>/<repo>`.
- `enabled: false` takes a worker out without deleting it.
- `localLabel` (top level) names this machine among the targets a run can be
  sent to (see "Targets and scheduling"); `Local` without it.

With no file, nothing changes: `worker pick` exits 3 and a repository's hook
keeps its own single-runner setup.

### Picking a worker

```bash
commit-queue worker list    # each worker: held slots and load, or why it is unreachable
commit-queue worker pick --needs linux --prefer android-e2e
```

`pick` probes every enabled worker at once over ssh (`--timeout`, default 4s
each; `--only` inside a queue run is more patient, whatever the timeout),
counting the slot locks a live process holds. Among workers that are
reachable, have every `--needs` capability and have a free slot, it prefers the
one with the most `--prefer` capabilities, then the smallest share of its slots
held, then the lowest load per CPU, then the order of the file. It prints
`WORKER_NAME`, `WORKER_HOST`, `WORKER_LABEL`, `WORKER_ROOT`, `WORKER_SLOTS`,
`WORKER_OS`, `WORKER_CAPABILITIES` and `WORKER_REASON` as single-quoted shell
assignments, safe for a hook to `eval` (`--json` for JSON). `WORKER_NAME` is
empty when the run should stay here: no capable worker answered, or every one
was busy. With `--when-busy wait`, a run whose workers are all busy goes to the
best of them anyway and waits there for a slot. Exit codes: 0 (a choice, local
included), 3 (no workers file), 1 (a broken workers file).

`WORKER_LABEL` is meant for the `label` of the where file (see "Where a run's
checks ran") and `WORKER_REASON` for its `reason`, so the dashboard's badge
names the worker.

### On the worker

`commit-queue worker lib` prints a bash library for the repository's runner
script to run behind, so a worker needs nothing from claude-hooks installed:

```bash
{ commit-queue worker lib; cat scripts/runner.sh; } | ssh "$WORKER_HOST" bash -s -- ...
```

| Function | Does |
| --- | --- |
| `worker_acquire_slot <root> <slots>` | waits for the lowest free `slot-<n>.lock` (a directory holding the owner's pid, made with an atomic `mkdir`); a lock whose owner is dead is taken over under a second `.takeover` lock, so two runs never both win. Sets `WORKER_SLOT` and `WORKER_LOCK`; call `worker_release_slot` from the runner's EXIT trap |
| `worker_slot_held <root> <n>` | a live process holds slot `<n>` |
| `worker_apply_slot_limits <slots>` | gives the run its share of the CPUs: `GOMAXPROCS` = CPUs/slots, and half that for `VITEST_MAX_WORKERS`, `JEST_MAX_WORKERS` and `E2E_WORKERS`; values already set win |
| `worker_sweep_stale <root> <pattern>` | stops processes matching `<pattern>` (`pgrep -f`) whose working directory is in a slot no live run holds, or in this run's own slot; a run killed mid-check leaves such servers behind |
| `worker_process_cwd <pid>` | a process's working directory: `/proc` on Linux, `lsof` on macOS |

Everything about one repository stays in that repository: installing
dependencies, building shared packages, local database setup, secrets, and
which test suites a worker may run.

### Freeing the local slot

A run whose checks went to a worker leaves this machine mostly idle, but would
hold one of its slots for the whole run. Once the hook has sent its checks off,
and has nothing heavy left to run here, it calls:

```bash
commit-queue handoff "$WORKER_LABEL"
```

That turns the run's numbered slot into a remote hold
(`slots/remote-<repo>-<name>.json`, slot number 0) and hands the slot to the
next waiter. The run still counts as held: `holds`, `require`, `stop`,
`requeue` and the dashboard see it, and the runner removes the hold when the
commit ends; a hold whose runner died is reaped like a slot. Remote holds do
not count toward this machine's slots: how many runs a worker takes at once is
up to its own slot locks. `status` lists such a run as `remote`, the dashboard
shows "on <worker>, slot-N handed back", and the log gets `[commit-slot] <name>
handed slot-<n> back; its checks run on <label>`. Outside a queued run
(`COMMIT_QUEUE_RUN` unset) `handoff` does nothing, so a hook can call it
unconditionally.
### Targets and scheduling

A repository whose pre-commit hook can run its checks where it is told opts in
with `commitQueue.targets: true` in `.pre-commit.json`. The queue then
schedules that repository's runs across every target: this machine's slots
(`--slots`, 2 by default) and each enabled worker's slots. A queued run's
target is one of:

- **Auto** (the default): the queue picks.
- **This machine**: labelled with the workers file's `localLabel`, such as
  `"localLabel": "M4"`; `Local` without one.
- **A worker**, by name.

Each time a slot frees up, the queue walks the line in serving order and gives
each waiter a target with a free slot:

- A pinned run takes only its own target. If that target is full, the run is
  passed over: it keeps its place and starts as soon as its target frees up,
  and the runs behind it are not held back.
- An Auto run takes the target with the smallest share of its slots in use. On
  a tie a worker goes before this machine, in the order of the workers file.
  With Tower (2 slots), M1 (1) and this Mac (2) all free, the first five Auto
  runs go to Tower, M1, the Mac, Tower, the Mac.
- A worker the dashboard's last probe found down takes no runs. The dashboard
  probes every 20 seconds and records the result in
  `<state>/workers-status.json`; a record older than three minutes, or none
  at all, counts as reachable. A worker that was answering is down only after
  two missed probes in a row, each given 10 seconds.
- Before a run sent to a worker starts its commit, the runner connects to the
  worker itself, for up to about 55 seconds with retries, since a record can be
  out of date (after this machine slept, say) and a slow network can take 10
  seconds for one connection. If the worker does not answer, it is recorded as
  down and the run goes back to the front of the line: an Auto run takes
  another target or waits, a pinned one waits for its worker. The log and the
  waiting row say so. The worker takes runs again as soon as it answers the
  dashboard's probe.
- Otherwise the line is first come, first served, as without targets.

A run sent to a worker holds no slot on this machine: it is a remote hold, as
after `handoff`. The runner passes the target to the hook as
`COMMIT_QUEUE_TARGET` (`local`, or the worker's name) and logs `[run-commit]
target: <target>`. A remote hold's log also gets `[commit-slot] <name> handed
slot-0 back; its checks run on <label>`. The hook runs its checks there, for
example with `commit-queue worker pick --only <name>`, which picks that worker
busy or not and exits 4 when it cannot take the run. A hook should fail the
commit then rather than run elsewhere: the queue has counted the run against
that worker.

A worker can also drop out later. The runner reads that from the log, where the
hook says it in a line of its own, with any name before the colon:

| Line | Meaning |
| --- | --- |
| `commit-queue: worker <name> is unreachable: …` | printed by `worker pick --only` |
| `pre-commit: could not push the snapshot to <host>…` | the worker did not get the commit |
| `pre-commit: lost the ssh connection to <host>` | the connection ended |
| `[runner] slot <n> …` | the run has started on the worker |

Before the run has started on the worker, it goes back to the front of the line,
at most three times. After that, a lost connection ends the whole run, the
checks still running here included, and frees its place: the commit fails with
`lost connection to <label>`, and is to be queued again.

Runs of a repository that has not opted in, and slots taken with
`commit-queue acquire`, always take one of this machine's slots. They are
first come, first served among themselves, as before. Their hook gets no
`COMMIT_QUEUE_TARGET` unless a person pinned the run.
So are tickets written by a `commit-queue` from before targets: a runner
upgraded while others wait keeps serving them in order. If an older runner
and a newer one reach for the same slot at once, the one that loses waits
for the next check instead of failing.

Pin a waiting run from the dashboard's target menu, next to its Cancel button,
or from the command line:

```bash
commit-queue target issue-12 m1-ci   # or: local, auto
commit-queue run --target m1-ci issue-12 <worktree> -F msg.txt   # from the start
```

A run that has started keeps its target: a pin applies only while the run
waits.

## Dashboard

```bash
commit-queue dashboard                 # http://127.0.0.1:4180
commit-queue dashboard --port 4181 --window 100
commit-queue dashboard --once          # print the bottleneck summary and exit
```

The page refreshes every two seconds. It lists each run on one line, and a click on a run opens a sheet with everything about it:

- **Running:** each commit's current step, progress and time in its slot. Its sheet has the actions (Skip e2e, Skip all checks, Pause / Resume, Back in line, Stop) and three tabs. **Checks** lists every step against its typical time, the ones still to come last, each with a skip button. **Timeline** shows when each ran. **Reports** shows the run's report folder. Slots taken with `acquire` show too, though they have no log.
  What a hook does itself shows as a step when it prints the lines pre-commit prints:
  `  ▶ 14:05:09 Name` as it starts, then `  ✅ Name (14:05:32, 23s)` or `  ❌ …`.
  Time after the last step that nothing names is **Finish (hooks, git)**.
- **Cloud:** the runs of cloud sessions, when this machine has an inbox (see "Runs in cloud sessions").
- **Waiting:** the line in serving order. Drag a row to reorder it, or drop it on a running commit to swap them. Its sheet moves it up or down, picks a target with a workers file (see "Targets and scheduling"), skips checks, or cancels it.
- **Recent:** the newest finished runs. A run's sheet says how it went, which checks wrote findings, its timeline and its reports.
- **Abandoned:** runs whose runner is gone, when there are any, with a way to clear them.
- **Stats:** p50/p95 per step over the last N runs, slot time split by test mode (`testConfig.parallel`), and the slowest runs.
- **Version:** the version the server was built as; click it for the changelog. When another build has replaced the binary since the server started, it says so: restart the dashboard to run it.

An open sheet follows its commit from the line to its result. Actions that end something (Stop, Back in line, Skip all checks) ask for a second click.

Some things the sheets say:

- **Steps without a result:** a step whose log never says how it ended shows as ended (grey, no time) once its group or its run has ended, and is left out of the typical times. Checks run at the same time, so another check ending does not end it.
- **Why a suite runs:** each e2e suite's step says which of its paths the commit changed and how many files, such as "apps/mobile (6 files), packages/backend (9 files); 3 ignored" (see `ignore` in [pre-commit](pre-commit.md#end-to-end-tests)).
- **Upcoming steps:** the checks a running commit has still to do come from the repository's newest finished run and from the run's own `.pre-commit.json`: a check its config turned off, and an e2e or oracle suite whose paths the commit does not touch, are left out, and a check that has never run is listed with no time estimate. Per-app steps (`Tests web`) come from the older run only.
- **Reports:** every run whose pre-commit announced a report folder (`Reports will be written to: …`) has a Reports tab: its `analysis-reports/<branch>_<stamp>/` folder grouped by check, opened on the first check that wrote `findings.txt`. Text shows inline (the last 1 MB of a long one, terminal colors stripped), screenshots and videos are previewed, HTML reports open in a sandboxed frame. A step has its own report button once its report is written, red when it wrote findings. While a run is going the file list reloads every few seconds, and a folder that is not there yet reads "Reports are still on their way from <runner>" (a remote run, whose reports its runner copies back) instead of "no longer exists". A run whose checks are split between this machine and a worker can give each part a folder of its own, `<report folder>/.parts/<part>/<branch>_<stamp>/`, and move their checks up into the report folder at the end; the parts are read as one report, also after a run that failed before it moved them. The folder is read where the run left it, so a removed worktree takes its reports with it.

### Changing the page

The page is a React app in `web/`, made of [shadcn](https://ui.shadcn.com) components (`bunx --bun shadcn@latest add <name>`). It is built apart from the Go server, so a change to it needs no new binary and no restart:

```bash
just web        # build it for the running dashboard; then reload the browser
just web-dev    # or edit it with live reload, on http://localhost:5173
just web-check  # format, lint, types and tests
```

`just web` puts the page in `~/.local/share/commit-queue/dashboard` (`--page` or `COMMIT_QUEUE_DASHBOARD_PAGE` for another folder). A release has the page of its commit built in. The server serves whichever was built last, so a new release replaces an older `just web`. The changelog sheet says which build of the page and of the server are running. `just build` and `just commit-queue` build the page in too when bun is installed; a plain `go build` has only a placeholder. `just web-dev` sends its calls to the running dashboard: its buttons act on real runs.

A change to the API and the page together still needs both: an older server answers a newer page until it is updated.

`just outdated` lists the packages of `web/` and the Go modules that have a newer version.

Every scan stores newly finished runs in `<state>/history.jsonl`. The first scan backfills every log on disk. `COMMIT_QUEUE_DASHBOARD_PORT` sets the default port. The page and its statistics cover every repo using the queue, each run labelled with its repo.

## How the queue works

State is plain files in one directory:

| Path | Meaning |
| --- | --- |
| `queue.lock` | Held (flock / LockFileEx) while state changes |
| `tickets/*.json` | One per waiter, with its arrival time and process id |
| `slots/slot-N.json` | One per held slot, with its owner's process id |
| `runs/<repo>/<name>.log`, `.exit` | Output and result of each `run` |
| `history.jsonl` | Finished runs, kept by the dashboard |

A waiter takes a slot only when its ticket is among the oldest N, where N is
the number of free slots, so **nobody is overtaken**. Waiters re-check every
second, so a freed slot is taken within about a second.

**Crashed callers do not block the queue.** A ticket whose waiting process
has exited is dropped, and a slot whose owner has exited is reclaimed on the
next check. A slot held longer than `staleMinutes` is reclaimed even if its
owner still looks alive, as a backstop against a reused process id.

## Scope and state directory

By default there is **one queue per machine**, because the CPU is what
commits share. A commit in one project waits behind a commit in another.

| Setting | State directory |
| --- | --- |
| `COMMIT_QUEUE_DIR` set | that directory |
| default (`scope: "machine"`) | `$XDG_STATE_HOME/claude-hooks/commit-queue`, else `~/.local/state/claude-hooks/commit-queue` (`%LOCALAPPDATA%\claude-hooks\commit-queue` on Windows) |
| `scope: "repo"` | `<git common dir>/commit-queue`, shared by the repo's worktrees |

## Configuration

`.pre-commit.json` in the worktree, all optional:

```jsonc
{
  "commitQueue": {
    // "machine" (default) or "repo"
    "scope": "machine",
    // Slots for a repo-scoped queue. A machine queue is shared by repos that
    // may disagree, so it takes --slots or COMMIT_QUEUE_SLOTS instead.
    "slots": 2,
    // Reclaim a slot held this long even if its owner looks alive. Default 60.
    "staleMinutes": 60,
    // The repo's pre-commit hook takes COMMIT_QUEUE_TARGET, so the queue may
    // schedule its runs onto remote workers (see "Targets and scheduling").
    "targets": false,
    // Reject a longer subject before queueing; commitlint would only reject it
    // after the whole suite. 0 = off.
    "maxHeaderLength": 100,
    // Runs in the worktree before the commit. Each KEY=VALUE line it prints
    // is added to the commit's environment; its stderr goes to the run log.
    "setupScript": "scripts/commit-queue-setup.sh"
  }
}
```

Slot count, in order of precedence: `--slots <n>` (before the command),
`COMMIT_QUEUE_SLOTS`, `commitQueue.slots` (repo scope only), then 2.

The setup script is where project-specific environment goes. For example, a
project whose tests need a particular Node version, and whose local Convex
backend cannot move files across volumes, might print:

```bash
#!/usr/bin/env bash
echo "PATH=$HOME/.nvm/versions/node/v24.19.0/bin:$PATH"
echo "TMPDIR=$(git rev-parse --git-common-dir)/convex-tmp"
```

On Windows a shell script runs with the bash that Git for Windows installs, not
with WSL's. Paths it prints must be ones Windows programs can read (`C:/...`).

## Log format

The log keeps the line formats of the shell queue this replaced, so one parser
reads old and new logs:

```text
[run-commit] queued at 1792084686 pid 4242 on feat/x in /path/to/worktree
[run-commit] subject: feat(x): do the thing
[commit-queue] issue-12 waiting, position 2 of the line
[commit-slot] reclaimed stale slot-1 from issue-9 (owner pid 4100 exited)
[commit-slot] issue-12 holds slot-1 from 14:40:14
...git commit and pre-commit output...
[commit-slot] issue-12 released slot-1
```

### Skips asked mid-run on a remote worker

pre-commit reads its skip list from the file `COMMIT_QUEUE_CONTROL` names,
rereading it every second, and from `COMMIT_QUEUE_SKIP`. For checks that run
on a worker, claude-hooks does both halves; a repository's glue only calls
them:

1. On the worker, the runner script (sent behind `commit-queue worker lib`)
   calls `worker_use_control` right after `worker_acquire_slot`. It exports
   `COMMIT_QUEUE_CONTROL=<root>/slot-<n>.control.json` for the checks, removes
   a file an earlier run left there, and prints
   `[worker] control file: <path>`. `worker_release_slot` removes the file.
2. On this machine, next to the ssh that runs the worker, the hook starts

   ```bash
   commit-queue worker sync-control --host "$host" --watch "$output_file" \
     --ssh-option ControlPath=/tmp/precommit-ssh-%C &
   ```

   where `$output_file` is where the run's output streams in. Once that
   output names the worker's control file, it copies this run's control file
   there every 2s while it changes (a missing file as `{}`; a file that does
   not parse is skipped), through a temporary name and a rename over the
   shared connection, and sets `"liveSkips": true` in the run's where file.
   It prints nothing and exits 0. Stop it with SIGTERM, then `wait`, before
   the run's last report copy: it finishes a copy in progress first.
3. Keep forwarding `COMMIT_QUEUE_SKIP` over ssh too: it holds the skips asked
   before the commit started, before the first copy arrives.

Nothing here names a repository, a worker or a step: any step a skip names
works, as it does on this machine. A pause travels the same way: the
control file's `pausedAt`, copied to the worker, freezes the checks there.

`sync-control` also carries one thing back. With `e2eConfig.endOnFailure`
(docs/pre-commit.md), a check that fails on the worker prints
`⏹ ending the end-to-end tests: <check> failed`. `sync-control` finds that line in
`$output_file` and puts it in this run's control file (`endSuites`), so the e2e
suites this machine runs for the same commit end too.
