import type {
  Device,
  LiveStep,
  OnDemandSuite,
  PendingStep,
  QueueState,
  RunningRun,
  RunRef,
  RunStep,
  WaitingRun,
} from "@/lib/types"

export const E2E_STEP = "End-to-end tests"

/** Most checks take milliseconds; drawing them only hides the slow ones. */
export const TIMELINE_MIN_MS = 1000

export function runKey(run: RunRef): string {
  return `${run.repoKey}/${run.name}`
}

export function sameRun(a: RunRef, b: RunRef): boolean {
  return a.repoKey === b.repoKey && a.name === b.name
}

/**
 * What to call a step: its suite's label, else its name. Skips, reports and
 * groups go by the name.
 */
export function shownName(step: { name: string; label?: string }): string {
  return step.label || step.name
}

/** Whether step is check, or a part of it such as "Tests web" of "Tests". */
function belongsTo(step: string, check: string): boolean {
  return step === check || step.startsWith(`${check} `)
}

function onThisMac(run: RunningRun, step: string): boolean {
  return (run.where?.macChecks ?? []).some((check) => belongsTo(step, check))
}

/**
 * Whether a skip asked now reaches step, at once or when the run's worker
 * starts (run.skipReach). When it never does, the checks there got the skip
 * list once, as the commit started, and only the checks on this Mac take a
 * later skip.
 */
export function skipReaches(run: RunningRun, step: string): boolean {
  return run.skipReach !== "never" || onThisMac(run, step)
}

/**
 * Whether step waits for the run's worker to start, which reads a skip asked
 * meanwhile as its checks start.
 */
export function waitsForWorker(run: RunningRun, step: string): boolean {
  return run.skipReach === "starting" && !onThisMac(run, step)
}

export function workerName(run: RunningRun): string {
  return run.where?.label || "the worker"
}

export function neverReachedReason(run: RunningRun): string {
  return `This run's checks on ${workerName(run)} cannot be reached: the repository's commit hook does not pass a skip or a pause on to the worker. Stop still works.`
}

export function isSkipAsked(
  run: { skipRequested: string[] | null },
  step: string
): boolean {
  return (run.skipRequested ?? []).some((name) => belongsTo(step, name))
}

/**
 * Whether a running run's e2e is over: it has e2e steps, none still running and
 * none still to come, so a skip would change nothing.
 */
export function e2eFinished(run: RunningRun): boolean {
  const seen = run.steps.filter((s) => belongsTo(s.name, E2E_STEP))
  if (!seen.length || seen.some((s) => s.result === "running")) return false
  return !run.pending.some((p) => belongsTo(p.name, E2E_STEP))
}

export interface OnDemandChoice {
  /** What its button names: a suite, or the group of several. */
  label: string
  suites: OnDemandSuite[]
}

/**
 * The suites in state, one choice each, and before them one for all of a group
 * that has more than one of them.
 */
export function onDemandChoices(
  suites: OnDemandSuite[],
  state: OnDemandSuite["state"]
): OnDemandChoice[] {
  const inState = suites.filter((s) => s.state === state)
  const groups = [...new Set(inState.flatMap((s) => s.group || []))]
  return [
    ...groups
      .map((label) => ({
        label,
        suites: inState.filter((s) => s.group === label),
      }))
      .filter((choice) => choice.suites.length > 1),
    ...inState.map((s) => ({ label: s.name, suites: [s] })),
  ]
}

/** Why a suite runs: which of its paths the commit changed. */
export function reasonText(step: { reason?: string }): string {
  return step.reason ? `Runs for: ${step.reason}` : ""
}

const GRID_ORDER: Partial<Record<RunStep["result"], number>> = {
  running: 0,
  failed: 1,
}

/** Running steps first, then failed ones, then the rest as they came. */
export function gridSteps(steps: LiveStep[]): LiveStep[] {
  const rank = (s: LiveStep) => GRID_ORDER[s.result] ?? 2
  return [...steps].sort((a, b) => rank(a) - rank(b) || a.seq - b.seq)
}

export interface Progress {
  done: number
  total: number
  percent: number
}

export function progress(run: RunningRun): Progress {
  const own = run.steps.filter((s) => !s.derived)
  const done = own.filter((s) => s.result !== "running").length
  const toCome = run.pending.filter(
    (p: PendingStep) => !isSkipAsked(run, p.name)
  )
  const total = own.length + toCome.length
  return {
    done,
    total,
    percent: total === 0 ? 0 : Math.round((done / total) * 100),
  }
}

export interface TimelineRow {
  step: RunStep
  /** Percentages of the timeline's width. */
  left: number
  width: number
  shownMs: number | null
}

export interface TimelineView {
  rows: TimelineRow[]
  spanMs: number
  hidden: number
}

/** The timeline of a run; nowMs is null for a finished one. */
export function timeline(
  run: {
    steps: RunStep[]
    state: string
    slotAcquiredAt: number | null
    finishedAt: number | null
  },
  nowMs: number | null
): TimelineView | null {
  const isGroup = (name: string) =>
    run.steps.some((other) => other.name.startsWith(`${name} `))
  const timed = run.steps.flatMap((step) =>
    step.result === "skipped" || step.startedAt === null || isGroup(step.name)
      ? []
      : [{ step, startedAt: step.startedAt }]
  )
  const drawn = timed.filter(
    ({ step }) =>
      step.endedAt === null || (step.durationMs ?? 0) >= TIMELINE_MIN_MS
  )
  if (drawn.length === 0) return null

  const start = run.slotAcquiredAt ?? Math.min(...drawn.map((d) => d.startedAt))
  const end = Math.max(
    run.finishedAt ?? 0,
    nowMs !== null && run.state !== "finished" ? nowMs : 0,
    ...drawn.map((d) => d.step.endedAt ?? d.startedAt)
  )
  const spanMs = Math.max(1, end - start)
  const rows = drawn
    .sort((a, b) => a.startedAt - b.startedAt)
    .map(({ step, startedAt }) => {
      const stop = step.endedAt ?? nowMs ?? startedAt
      return {
        step,
        left: ((startedAt - start) / spanMs) * 100,
        width: ((stop - startedAt) / spanMs) * 100,
        shownMs: step.endedAt === null ? stop - startedAt : step.durationMs,
      }
    })
  return { rows, spanMs, hidden: timed.length - drawn.length }
}

/**
 * Each machine's slots in use, such as "M4 1/2 · Tower 2/2 · M1 down"; without
 * workers, this machine's.
 */
export function slotUse(state: QueueState): string {
  const devices = state.devices ?? []
  if (devices.length < 2) {
    const busy = state.running.length + state.heldWithoutRun.length
    return `${busy} of ${state.slotCount} slots`
  }
  return devices
    .map((d) =>
      d.down ? `${d.label} down` : `${d.label} ${d.used}/${d.slots}`
    )
    .join(" · ")
}

export function slotHolders(state: QueueState): string {
  return (
    state.slots
      .map((s) => {
        const place = s.worker || `slot-${s.slot}`
        return `${place}: ${s.owner || "?"}${s.repo ? ` (${s.repo})` : ""}`
      })
      .join(", ") || "no slots held"
  )
}

/** ids with moved put before or after the row of target. */
export function movedTo(
  ids: string[],
  moved: string,
  target: string,
  after: boolean
): string[] {
  if (moved === target) return ids
  const rest = ids.filter((id) => id !== moved)
  rest.splice(rest.indexOf(target) + (after ? 1 : 0), 0, moved)
  return rest
}

/** ids with id moved one place up (-1) or down (1), or null at the end. */
export function nudged(ids: string[], id: string, by: -1 | 1): string[] | null {
  const from = ids.indexOf(id)
  const to = from + by
  if (from < 0 || to < 0 || to >= ids.length) return null
  const out = [...ids]
  out[from] = ids[to]
  out[to] = id
  return out
}

/** The waiting runs in the order of ids, numbered again. */
export function inOrder(waiting: WaitingRun[], ids: string[]): WaitingRun[] {
  const byId = new Map(waiting.map((w) => [w.id, w]))
  return ids
    .flatMap((id) => byId.get(id) ?? [])
    .map((w, i) => ({ ...w, position: i + 1 }))
}

/** What a running run is doing now, for its row on the home page. */
export function currentSteps(run: RunningRun): string {
  const running = run.steps.filter((s) => s.result === "running")
  // "Tests" says nothing beside "Tests web", which is part of it.
  const own = running.filter(
    (s) => !running.some((other) => other.name.startsWith(`${s.name} `))
  )
  if (own.length) return own.map(shownName).join(", ")
  return run.pending.length ? "Starting the next check" : "Finishing"
}

/** The worker a waiting run is pinned to, when it does not answer. */
export function downTarget(
  state: QueueState,
  run: WaitingRun
): Device | undefined {
  return (state.devices ?? []).find((d) => d.down && d.name === run.target)
}
