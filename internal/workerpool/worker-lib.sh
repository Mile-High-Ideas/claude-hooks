# shellcheck shell=bash
# claude-hooks worker library: the repository-independent half of a remote
# pre-commit run, on the worker. `commit-queue worker lib` prints it; a
# repository's runner script is sent to the worker over ssh behind it:
#
#   { commit-queue worker lib; cat runner.sh; } | ssh <host> bash -s -- <args>
#
# Works under bash 3.2 (macOS) and later, on Linux and macOS.
#
#   worker_acquire_slot <root> <slots>   wait for a free slot lock; sets
#                                        WORKER_SLOT and WORKER_LOCK
#   worker_end_with_connection           end this run, and everything it
#                                        started, when its ssh connection
#                                        closes; worker_acquire_slot calls it
#   worker_release_slot                  free it; call it from the runner's
#                                        EXIT trap (the library sets no trap,
#                                        so it never replaces the runner's)
#   worker_use_control                   give this slot's checks a control
#                                        file of their own (exports
#                                        COMMIT_QUEUE_CONTROL), which the Mac's
#                                        `commit-queue worker sync-control`
#                                        keeps a copy of the run's in, so a
#                                        skip or pause asked mid-run reaches
#                                        them
#   worker_slot_held <root> <n>          a live run holds slot <n>
#   worker_cpus                          this machine's CPU count
#   worker_apply_slot_limits <slots>     cap each tool's workers to one slot's
#                                        share of the CPUs
#   worker_process_cwd <pid>             a process's working directory
#   worker_sweep_stale <root> <pattern>  stop processes matching <pattern>
#                                        left in a slot no live run holds
#
# Slots are machine-wide, not per repository: every repository's runs take
# <root>/slot-<n>.lock, and keep their checkout at <root>/slot-<n>/<repo>, so
# two repositories sharing a worker never run more than its slots at once.

WORKER_SLOT=""
WORKER_LOCK=""
WORKER_CONTROL=""
WORKER_WATCH=""

worker_log() {
  echo "[worker] $*"
}

# A slot is held by the pid file in its lock directory, <lock>/pid. The file
# is claimed with bash's noclobber, which opens it O_EXCL: of several runs
# only one creates it, whatever the platform's mkdir does. (An exclusive
# mkdir was the claim before, and both runs of a race "won" it on GitHub's
# ubuntu runners, whose mkdir reported success for a directory another run
# had just made.) A lock whose owner is gone (a dropped ssh session) is
# taken over, see worker_take_over_stale_lock.
worker_claim() {
  (set -o noclobber; echo $$ >"$1") 2>/dev/null
}

worker_try_lock() {
  local dir="$1"
  mkdir -p "$dir" 2>/dev/null
  worker_claim "$dir/pid" && return 0
  worker_take_over_stale_lock "$dir"
}

# True when pid file $1 names a process that is gone.
worker_pid_file_is_dead() {
  local owner
  owner="$(cat "$1" 2>/dev/null)"
  [ -n "$owner" ] && ! kill -0 "$owner" 2>/dev/null
}

worker_owner_is_dead() {
  worker_pid_file_is_dead "$1/pid"
}

# Removing a dead owner's pid file and claiming ours are two steps, so two
# runs that both saw the dead pid could each remove a claim and both "win".
# The removal is serialised by a second claim (<lock>.takeover, a pid file
# made the same way), held only for these few lines: under it the owner is
# checked again, and only one run removes the stale pid. The slot itself
# still goes to whoever's claim of it succeeds next, which is atomic. A
# takeover claim left by a run killed inside this function is cleared the
# same way, by checking its pid.
worker_take_over_stale_lock() {
  local dir="$1" takeover="$1.takeover" won=1
  worker_owner_is_dead "$dir" || return 1
  # Tests widen the race window here so two runs both see the dead owner.
  [ -n "${WORKER_TEST_TAKEOVER_DELAY:-}" ] && sleep "$WORKER_TEST_TAKEOVER_DELAY"
  # A takeover lock from before pid files (a directory) is cleared like a
  # stale one.
  [ -d "$takeover" ] && worker_owner_is_dead "$takeover" && rm -rf "$takeover"
  if ! worker_claim "$takeover"; then
    worker_pid_file_is_dead "$takeover" && rm -f "$takeover"
    return 1
  fi
  if worker_owner_is_dead "$dir"; then
    rm -f "$dir/pid"
    worker_claim "$dir/pid" && won=0
  fi
  rm -f "$takeover"
  return "$won"
}

# sshd sends a run nothing when the Mac's end of the connection goes (a commit
# stopped or requeued, a runner killed, a link lost), so the run would go on,
# holding its slot, for a commit that is over. The worker's commit-queue
# watches the connection; one too old to does nothing here. Not a job of this
# shell, or a runner's `wait` would wait for it.
worker_end_with_connection() {
  [ -z "$WORKER_WATCH" ] || return 0
  case "$(commit-queue worker 2>&1)" in *end-with*) ;; *) return 0 ;; esac
  commit-queue worker end-with $$ </dev/null 2>/dev/null &
  WORKER_WATCH=$!
  disown "$WORKER_WATCH" 2>/dev/null
}

# Waits for the lowest free slot in 1..<slots>. <root> is made absolute
# first, so the lock is found again after the run moves into its checkout.
worker_acquire_slot() {
  local root="$1" slots="$2" n waited=0
  mkdir -p "$root" && root="$(cd "$root" && pwd -P)" || return 1
  worker_end_with_connection
  while :; do
    for n in $(seq 1 "$slots"); do
      if worker_try_lock "$root/slot-$n.lock"; then
        WORKER_LOCK="$root/slot-$n.lock"
        WORKER_SLOT="$n"
        return 0
      fi
    done
    [ "$waited" -eq 0 ] && worker_log "all $slots slots are busy, waiting for one"
    waited=1
    sleep "${WORKER_POLL_SECONDS:-2}"
  done
}

worker_release_slot() {
  [ -n "$WORKER_WATCH" ] && kill "$WORKER_WATCH" 2>/dev/null
  WORKER_WATCH=""
  [ -n "$WORKER_CONTROL" ] && rm -f "$WORKER_CONTROL" "$WORKER_CONTROL.tmp"
  WORKER_CONTROL=""
  # The pid file, then the directory only if nothing else is in it: a run
  # that claims the slot the moment the pid file goes keeps its claim.
  if [ -n "$WORKER_LOCK" ]; then
    rm -f "$WORKER_LOCK/pid"
    rmdir "$WORKER_LOCK" 2>/dev/null
  fi
  WORKER_LOCK=""
}

# Points this run's checks (pre-commit reads COMMIT_QUEUE_CONTROL every
# second) at a control file of the slot's own, next to its lock:
# <root>/slot-<n>.control.json. A file left by an earlier run is removed
# first; until the Mac sends a copy the file is missing, which is an empty
# skip list. The "[worker] control file: <path>" line tells
# `commit-queue worker sync-control` on the Mac where to write. Call it after
# worker_acquire_slot.
worker_use_control() {
  [ -n "$WORKER_LOCK" ] || return 1
  WORKER_CONTROL="${WORKER_LOCK%.lock}.control.json"
  rm -f "$WORKER_CONTROL" "$WORKER_CONTROL.tmp"
  export COMMIT_QUEUE_CONTROL="$WORKER_CONTROL"
  worker_log "control file: $WORKER_CONTROL"
}

# True when a live run holds slot <n>'s lock.
worker_slot_held() {
  local owner
  owner="$(cat "$1/slot-$2.lock/pid" 2>/dev/null)"
  [ -n "$owner" ] && kill -0 "$owner" 2>/dev/null
}

worker_cpus() {
  nproc 2>/dev/null || sysctl -n hw.ncpu 2>/dev/null || getconf _NPROCESSORS_ONLN 2>/dev/null || echo 2
}

# Each slot's share of the CPUs. Every tool sizes itself to the whole
# machine by default (vitest takes all CPUs but one per suite, jest and
# Playwright half), so two runs at once ran several times as many workers as
# there are CPUs. A slot gets CPUs/slots for Go tools (tsgo, esbuild, the
# pre-commit binary) and half of that for each test runner's workers, since
# app suites and then e2e suites run side by side. A value already set wins.
worker_apply_slot_limits() {
  local slots="$1" cpus share half
  cpus="$(worker_cpus)"
  share=$((cpus / slots))
  [ "$share" -ge 1 ] || share=1
  half=$((share / 2))
  [ "$half" -ge 1 ] || half=1
  export GOMAXPROCS="${GOMAXPROCS:-$share}"
  export VITEST_MAX_WORKERS="${VITEST_MAX_WORKERS:-$half}"
  export JEST_MAX_WORKERS="${JEST_MAX_WORKERS:-$half}"
  export E2E_WORKERS="${E2E_WORKERS:-$half}"
  worker_log "slot ${WORKER_SLOT:-?}: $share of $cpus CPUs (workers: vitest $VITEST_MAX_WORKERS, jest $JEST_MAX_WORKERS, playwright $E2E_WORKERS)"
}

# A process's working directory: /proc on Linux, lsof on macOS.
worker_process_cwd() {
  if [ -d /proc/self ]; then
    readlink "/proc/$1/cwd" 2>/dev/null
    return
  fi
  lsof -a -p "$1" -d cwd -Fn 2>/dev/null | sed -n 's/^n//p' | head -n 1
}

worker_pids_matching() {
  pgrep -f "$1" 2>/dev/null
}

# Stops each process matching <pattern> whose working directory is in a
# slot's checkout that no live run owns: this run's own slot (none of its
# checks is running yet, or all have ended), or a slot whose lock is free or
# held by a dead run. A run killed mid-check leaves such processes (a local
# database backend, say) reparented to init, holding memory and ports. A live
# run's processes in another slot stay.
worker_sweep_stale() {
  local base pid cwd n stopped=0
  base="$(cd "$1" 2>/dev/null && pwd -P)" || return 0
  for pid in $(worker_pids_matching "$2"); do
    cwd="$(worker_process_cwd "$pid")" || continue
    case "$cwd" in
      "$base"/slot-*/*) ;;
      *) continue ;;
    esac
    n="${cwd#"$base"/slot-}"
    n="${n%%/*}"
    if [ "$n" != "$WORKER_SLOT" ] && worker_slot_held "$base" "$n"; then continue; fi
    kill "$pid" 2>/dev/null && stopped=$((stopped + 1))
  done
  [ "$stopped" -eq 0 ] || worker_log "stopped $stopped process(es) matching '$2' left by runs that ended"
  return 0
}
