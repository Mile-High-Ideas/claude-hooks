#!/usr/bin/env bash
# Runs `go test ./...` on a Linux worker from the claude-hooks worker pool,
# against exactly what is staged, as the GitHub test and release jobs do on
# ubuntu-latest. A Mac's own `go test ./...` misses what only fails on
# Linux (TestTakeoverRaceHasOneWinner failed every GitHub run for a day
# while passing here).
#
# On Linux this does nothing: the hook's own `go test ./...` is the Linux
# run. CLAUDE_HOOKS_LINUX_TESTS=skip skips it, saying so; there is no
# silent skip, so a commit made without a Linux worker says it was not
# tested there.
#
# The staged tree is snapshotted as a dangling commit on HEAD (no branch or
# index change), pushed to the worker's bare mirror (~/mirrors/claude-hooks.git,
# created on first use) under a per-run ref, and tested in
# ~/precommit/slot-<n>/claude-hooks behind the worker library's slot locks,
# which the worker shares with every repository's pre-commit runs.
set -uo pipefail

repo="claude-hooks"
mirror="mirrors/$repo.git"
ssh_opts=(-o BatchMode=yes -o ConnectTimeout=10)

say() {
  echo "linux-tests: $*" >&2
}

skip_reason() {
  [ "$(uname -s)" = Linux ] && { echo "this machine is Linux"; return 0; }
  [ "${CLAUDE_HOOKS_LINUX_TESTS:-}" = skip ] && { echo "CLAUDE_HOOKS_LINUX_TESTS=skip"; return 0; }
  return 1
}

# Picks a Linux worker; sets WORKER_HOST, WORKER_ROOT and WORKER_SLOTS.
pick_worker() {
  local out WORKER_NAME="" WORKER_LABEL="" WORKER_OS="" WORKER_CAPABILITIES="" WORKER_REASON=""
  command -v commit-queue >/dev/null 2>&1 || { say "commit-queue is not on PATH"; return 1; }
  out="$(commit-queue worker pick --needs linux --when-busy wait --timeout 15s)" || {
    say "no worker pool to pick a Linux worker from (commit-queue worker list says why)"
    return 1
  }
  # pick prints single-quoted assignments of WORKER_* names only.
  eval "$out"
  if [ -z "$WORKER_NAME" ]; then
    say "no Linux worker can take the run (${WORKER_REASON#auto: })"
    return 1
  fi
  say "testing on $WORKER_LABEL ($WORKER_HOST)"
}

snapshot_staged() {
  local tree head
  tree="$(git write-tree)" && head="$(git rev-parse --verify -q HEAD)" || return 1
  printf '%s %s\n' "$(git commit-tree "$tree" -p "$head" -m 'linux-tests snapshot')" "$head"
}

# Runs on the worker, behind the worker library: takes a slot, checks out
# the snapshot and runs the tests with no git variables of the Mac's.
remote_script() {
  cat <<'EOF'
set -uo pipefail
for profile in "$HOME/.profile" "$HOME/.zprofile"; do
  [ -f "$profile" ] && . "$profile" >/dev/null 2>&1
done
mirror="$HOME/$1" root="$HOME/$2" slots="$3" repo="$4" ref="$5" snap="$6"
root="$(mkdir -p "$root" && cd "$root" && pwd -P)" || exit 1
cleanup() {
  worker_release_slot
  git --git-dir="$mirror" update-ref -d "$ref" 2>/dev/null
}
trap cleanup EXIT
worker_acquire_slot "$root" "$slots" || exit 1
dir="$root/slot-$WORKER_SLOT/$repo"
echo "[linux-tests] slot $WORKER_SLOT on $(hostname)"
if [ ! -d "$dir/.git" ]; then
  git init -q "$dir" && git -C "$dir" remote add origin "$mirror" || exit 1
fi
git -C "$dir" fetch -q origin "+$ref:refs/linux-tests/current" &&
  git -C "$dir" checkout -q --force --detach "$snap" &&
  git -C "$dir" clean -fdq || exit 1
cd "$dir" || exit 1
worker_apply_slot_limits "$slots"
# ssh passes the run's skips on; they are not for the tests.
unset COMMIT_QUEUE_SKIP
# In a control group with a ceiling on processes, memory and time, so a test
# that starts processes without end stops itself and not the worker, and
# nothing it started outlives it, whatever session it moved to.
limit=(systemd-run --user --scope --quiet --collect -p TasksMax=3000 -p MemoryMax=16G -p MemorySwapMax=0 -p RuntimeMaxSec=900)
if "${limit[@]}" true 2>/dev/null; then
  "${limit[@]}" go test ./... </dev/null
else
  echo "[linux-tests] no systemd user session here: only a time limit applies"
  timeout --kill-after=10 900 go test ./... </dev/null
fi
EOF
}

main() {
  local reason snap head ref lib status
  if reason="$(skip_reason)"; then
    say "skipped: $reason"
    return 0
  fi
  local WORKER_HOST="" WORKER_ROOT="" WORKER_SLOTS=""
  pick_worker || {
    say "no Linux test run, so the commit is blocked. CLAUDE_HOOKS_LINUX_TESTS=skip commits without it."
    return 1
  }
  read -r snap head < <(snapshot_staged) || return 1
  [ -n "${snap:-}" ] || return 1
  lib="$(commit-queue worker lib)" && [ -n "$lib" ] || { say "commit-queue worker lib failed; rebuild claude-hooks"; return 1; }
  ref="refs/linux-tests/$(hostname -s 2>/dev/null || echo mac)-$$-$(date +%s)"

  ssh "${ssh_opts[@]}" "$WORKER_HOST" "git init -q --bare $(printf '%q' "$mirror") 2>/dev/null; true" </dev/null ||
    { say "could not reach $WORKER_HOST"; return 1; }
  git push -q "$WORKER_HOST:$mirror" "+$snap:$ref" ||
    { say "could not push the snapshot to $WORKER_HOST:$mirror"; return 1; }

  ssh "${ssh_opts[@]}" "$WORKER_HOST" "bash -s -- $(printf '%q ' "$mirror" "$WORKER_ROOT" "$WORKER_SLOTS" "$repo" "$ref" "$snap")" \
    < <(printf '%s\n' "$lib"; remote_script)
  status=$?
  [ "$status" -eq 0 ] || say "go test ./... failed on $WORKER_HOST (Linux)"
  return "$status"
}

main "$@"
