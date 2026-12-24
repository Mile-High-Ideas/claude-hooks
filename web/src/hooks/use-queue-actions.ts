import { useCallback, useMemo, useState } from "react"
import { toast } from "sonner"

import { errorText, post } from "@/lib/api"
import { E2E_STEP, inOrder, runKey, sameRun } from "@/lib/runs"
import type { OnDemandSuite, QueueState, RunRef, SuiteGroup } from "@/lib/types"

/** An action that was refused or did not arrive, shown with its run. */
export interface Problem {
  what: string
  why: string
}

type Patch = (change: (state: QueueState) => QueueState) => void

interface Skippable extends RunRef {
  skipRequested: string[] | null
  suiteGroups?: SuiteGroup[]
  onDemand?: OnDemandSuite[]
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
  setBusy: (run: RunRef, busy: boolean) => void,
  setProblem: (run: RunRef, problem: Problem | null) => void
) {
  /**
   * about is the run it is for: a failure stays with it until it is dealt
   * with. Without one it is a passing message.
   */
  const send = async (
    path: string,
    body: object,
    failure: string,
    about?: RunRef
  ) => {
    if (about) setProblem(about, null)
    try {
      await post(path, body)
      return true
    } catch (error) {
      const why = errorText(error)
      if (about) setProblem(about, { what: failure, why })
      else toast.error(failure, { description: why, duration: 10000 })
      return false
    }
  }

  /** Asks for a stop, and shows the run as stopping until the next poll does. */
  const askToStop = async (
    path: string,
    run: RunRef,
    failure: string,
    goingBack: boolean
  ) => {
    setBusy(run, true)
    if (await send(path, ref(run), failure, run))
      patch((s) => ({
        ...s,
        running: s.running.map((r) =>
          sameRun(r, run) ? { ...r, stopAskedAt: Date.now(), goingBack } : r
        ),
      }))
    setBusy(run, false)
  }

  return {
    stop: (run: RunRef) =>
      askToStop("/api/runs/stop", run, `Could not stop ${run.name}`, false),

    requeue: (run: RunRef) =>
      askToStop(
        "/api/runs/requeue",
        run,
        `Could not requeue ${run.name}`,
        true
      ),

    skipChecks: async (run: RunRef) => {
      setBusy(run, true)
      const failure = `Could not skip ${run.name}'s checks`
      await send("/api/runs/skip-checks", ref(run), failure, run)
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
      if (await send("/api/runs/skip", body, failure, run))
        patch((s) => withRun(s, run, (r) => withSkips(r, [E2E_STEP], undo)))
    },

    skipGroup: async (run: RunRef, { group, steps, undo }: SuiteGroup) => {
      const body = { ...ref(run), steps, ...(undo && { undo }) }
      const failure = `Could not ${undo ? "run" : "skip"} ${group} e2e`
      if (!(await send("/api/runs/skip", body, failure, run))) return
      // The next poll says what is left to skip, and the badge.
      patch((s) =>
        withRun(s, run, (r) => ({
          ...withSkips(r, steps, Boolean(undo)),
          suiteGroups: r.suiteGroups?.filter((g) => g.group !== group),
        }))
      )
    },

    /** Asks for on-demand suites to run, or takes that back. */
    askE2E: async (run: RunRef, suites: OnDemandSuite[], undo: boolean) => {
      const names = suites.map((s) => s.suite)
      const body = { ...ref(run), suites: names, ...(undo && { undo }) }
      const shown = suites.map((s) => s.name).join(" and ")
      const failure = undo
        ? `Could not take back ${shown} e2e`
        : `Could not add ${shown} e2e`
      if (!(await send("/api/runs/with-e2e", body, failure, run))) return
      patch((s) =>
        withRun(s, run, (r) => ({
          ...r,
          onDemand: r.onDemand?.map((o) =>
            names.includes(o.suite)
              ? { ...o, state: undo ? "offered" : "asked" }
              : o
          ),
        }))
      )
    },

    pause: async (run: RunRef, resume: boolean) => {
      const body = { ...ref(run), ...(resume && { resume }) }
      const failure = `Could not ${resume ? "resume" : "pause"} ${run.name}`
      if (!(await send("/api/runs/pause", body, failure, run))) return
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
      if (!(await send("/api/runs/target", body, failure, run))) return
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
        `Could not swap ${waiting.name} with ${running.name}`,
        waiting
      )
    },

    removeAbandoned: async (run: RunRef) => {
      const failure = `Could not remove ${run.name}`
      if (await send("/api/abandoned/remove", ref(run), failure, run))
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
  const [problems, setProblems] = useState<ReadonlyMap<string, Problem>>(
    new Map()
  )

  const setProblem = useCallback(
    (run: RunRef, problem: Problem | null) =>
      setProblems((last) => {
        const next = new Map(last)
        if (problem) next.set(runKey(run), problem)
        else next.delete(runKey(run))
        return next
      }),
    []
  )

  const actions = useMemo(
    () =>
      createActions(
        patch,
        (run, on) =>
          setBusy((last) => {
            const next = new Set(last)
            if (on) next.add(runKey(run))
            else next.delete(runKey(run))
            return next
          }),
        setProblem
      ),
    [patch, setProblem]
  )
  return { actions, busy, problems, setProblem }
}
