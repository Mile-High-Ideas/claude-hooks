import { useMemo, useState } from "react"
import { toast } from "sonner"

import { errorText, post } from "@/lib/api"
import { E2E_STEP, inOrder, runKey, sameRun } from "@/lib/runs"
import type { QueueState, RunRef, SuiteGroup } from "@/lib/types"

/** A stopped runner needs a moment to exit; its buttons stay off that long. */
const EXIT_MS = 15000

type Patch = (change: (state: QueueState) => QueueState) => void

interface Skippable extends RunRef {
  skipRequested: string[] | null
  suiteGroups?: SuiteGroup[]
}

function ref({ repoKey, name }: RunRef): RunRef {
  return { repoKey, name }
}

/** state with change applied to the running or waiting run. */
function withRun(
  state: QueueState,
  run: RunRef,
  change: <T extends Skippable>(run: T) => T
): QueueState {
  return {
    ...state,
    running: state.running.map((r) => (sameRun(r, run) ? change(r) : r)),
    waiting: state.waiting.map((w) => (sameRun(w, run) ? change(w) : w)),
  }
}

function withSkips<T extends Skippable>(
  run: T,
  steps: string[],
  undo: boolean
): T {
  const others = (run.skipRequested ?? []).filter((s) => !steps.includes(s))
  return { ...run, skipRequested: undo ? others : [...others, ...steps] }
}

function createActions(
  patch: Patch,
  setBusy: (run: RunRef, busy: boolean) => void
) {
  const send = async (path: string, body: object, failure: string) => {
    try {
      await post(path, body)
      return true
    } catch (error) {
      toast.error(failure, { description: errorText(error), duration: 10000 })
      return false
    }
  }

  const sendAndWaitForExit = async (
    path: string,
    run: RunRef,
    failure: string
  ) => {
    setBusy(run, true)
    const sent = await send(path, ref(run), failure)
    if (sent) setTimeout(() => setBusy(run, false), EXIT_MS)
    else setBusy(run, false)
  }

  return {
    stop: (run: RunRef) =>
      sendAndWaitForExit("/api/runs/stop", run, `Could not stop ${run.name}`),

    requeue: (run: RunRef) =>
      sendAndWaitForExit(
        "/api/runs/requeue",
        run,
        `Could not requeue ${run.name}`
      ),

    skipChecks: async (run: RunRef) => {
      setBusy(run, true)
      const failure = `Could not skip ${run.name}'s checks`
      await send("/api/runs/skip-checks", ref(run), failure)
      setBusy(run, false)
    },

    skipStep: async (run: RunRef, step: string) => {
      const body = { ...ref(run), step }
      if (await send("/api/runs/skip", body, `Could not skip ${step}`))
        patch((s) => withRun(s, run, (r) => withSkips(r, [step], false)))
    },

    skipE2E: async (run: RunRef, undo: boolean) => {
      const body = { ...ref(run), step: E2E_STEP, ...(undo && { undo }) }
      const failure = `Could not ${undo ? "run" : "skip"} e2e`
      if (await send("/api/runs/skip", body, failure))
        patch((s) => withRun(s, run, (r) => withSkips(r, [E2E_STEP], undo)))
    },

    skipGroup: async (run: RunRef, { group, steps, undo }: SuiteGroup) => {
      const body = { ...ref(run), steps, ...(undo && { undo }) }
      const failure = `Could not ${undo ? "run" : "skip"} ${group} e2e`
      if (!(await send("/api/runs/skip", body, failure))) return
      // The next poll says what is left to skip, and the badge.
      patch((s) =>
        withRun(s, run, (r) => ({
          ...withSkips(r, steps, Boolean(undo)),
          suiteGroups: r.suiteGroups?.filter((g) => g.group !== group),
        }))
      )
    },

    pause: async (run: RunRef, resume: boolean) => {
      const body = { ...ref(run), ...(resume && { resume }) }
      const failure = `Could not ${resume ? "resume" : "pause"} ${run.name}`
      if (!(await send("/api/runs/pause", body, failure))) return
      const pausedAt = resume ? 0 : Date.now()
      patch((s) => ({
        ...s,
        running: s.running.map((r) =>
          sameRun(r, run) ? { ...r, pausedAt } : r
        ),
      }))
    },

    setTarget: async (run: RunRef, target: string) => {
      const body = { ...ref(run), target }
      const failure = `Could not change the target of ${run.name}`
      if (!(await send("/api/runs/target", body, failure))) return
      patch((s) => ({
        ...s,
        waiting: s.waiting.map((w) => (sameRun(w, run) ? { ...w, target } : w)),
      }))
    },

    /** Shows the new order at once; the next poll shows what the queue holds. */
    reorder: async (ids: string[]) => {
      patch((s) => ({ ...s, waiting: inOrder(s.waiting, ids) }))
      await send("/api/waiting/reorder", { ids }, "Could not reorder the line")
    },

    /** Gives the running run's slot to the waiting one. */
    swap: async (running: RunRef, waiting: RunRef) => {
      await send(
        "/api/runs/swap",
        { running: ref(running), waiting: ref(waiting) },
        `Could not swap ${waiting.name} with ${running.name}`
      )
    },

    removeAbandoned: async (run: RunRef) => {
      const failure = `Could not remove ${run.name}`
      if (await send("/api/abandoned/remove", ref(run), failure))
        patch((s) => ({
          ...s,
          abandoned: s.abandoned.filter((r) => !sameRun(r, run)),
        }))
    },
  }
}

export type QueueActions = ReturnType<typeof createActions>

export function useQueueActions(patch: Patch) {
  const [busy, setBusy] = useState<ReadonlySet<string>>(new Set())

  const actions = useMemo(
    () =>
      createActions(patch, (run, on) =>
        setBusy((last) => {
          const next = new Set(last)
          if (on) next.add(runKey(run))
          else next.delete(runKey(run))
          return next
        })
      ),
    [patch]
  )
  return { actions, busy }
}
