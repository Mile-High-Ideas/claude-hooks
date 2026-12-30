import { sameRun } from "@/lib/runs"
import type { QueueState, Run, RunningRun, WaitingRun } from "@/lib/types"

/** The run a sheet is about. */
export interface Selection {
  repoKey: string
  name: string
  /** Set for a finished run: names are used again by later commits. */
  finishedId?: string
  /** Set for a cloud session's run, which the queue here does not have. */
  cloudId?: string
}

export type Found =
  | { kind: "waiting"; run: WaitingRun }
  | { kind: "running" | "abandoned"; run: RunningRun }
  | { kind: "finished"; run: Run }

/**
 * Finds a selected run wherever it is now, so that an open sheet follows a
 * commit from the line to its result. Null once the page no longer lists it.
 */
export function findRun(state: QueueState, wanted: Selection): Found | null {
  if (wanted.finishedId) {
    const run = state.recent.find((r) => r.id === wanted.finishedId)
    return run ? { kind: "finished", run } : null
  }
  const running = state.running.find((r) => sameRun(r, wanted))
  if (running) return { kind: "running", run: running }
  const waiting = state.waiting.find((w) => sameRun(w, wanted))
  if (waiting) return { kind: "waiting", run: waiting }
  const abandoned = state.abandoned.find((r) => sameRun(r, wanted))
  if (abandoned) return { kind: "abandoned", run: abandoned }
  const finished = state.recent.find((r) => sameRun(r, wanted))
  return finished ? { kind: "finished", run: finished } : null
}
