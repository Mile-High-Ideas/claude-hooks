import { useState } from "react"

import { useDashboard } from "@/components/dashboard/dashboard-context"
import { Hint } from "@/components/dashboard/hint"
import { ToneBadge } from "@/components/dashboard/tone-badge"
import { Button } from "@/components/ui/button"
import {
  isSkipAsked,
  shownName,
  skipReaches,
  waitsForWorker,
  workerName,
} from "@/lib/runs"
import type { RunningRun } from "@/lib/types"

interface SkipStep {
  name: string
  label?: string
  finishing?: boolean
}

/**
 * What became of a skip that was asked. A check this machine runs reads the
 * skip list as it changes. One on a worker that cannot take a skip mid-run saw
 * only the list its commit started with, and only if the repository's hook
 * forwards it: once such a step is running, the skip did not reach it.
 */
function SkipAsked({
  run,
  step,
  running,
}: {
  run: RunningRun
  step: SkipStep
  running: boolean
}) {
  const worker = workerName(run)
  const shown = shownName(step)
  if (waitsForWorker(run, step.name))
    return (
      <ToneBadge
        tone="warning"
        small
        hint={`Kept for this run: ${worker} reads it as its checks start`}
      >
        will skip when it starts
      </ToneBadge>
    )
  if (skipReaches(run, step.name))
    return (
      <ToneBadge tone="warning" small>
        skip requested
      </ToneBadge>
    )
  if (running)
    return (
      <ToneBadge
        tone="failure"
        small
        hint={`Skip asked, but ${shown} is running on ${worker}: its checks never got the skip (the commit's hook does not forward COMMIT_QUEUE_SKIP, or the skip came after the commit started), and a running check there cannot be stopped from here`}
      >
        not skipped on {worker}
      </ToneBadge>
    )
  return (
    <ToneBadge
      tone="warning"
      small
      hint={`Reaches ${shown} on ${worker} only if the commit started with the skip and its hook forwards COMMIT_QUEUE_SKIP; it cannot be stopped there once running`}
    >
      skip requested (if {worker} got it)
    </ToneBadge>
  )
}

/** A running or upcoming step's skip button, or what became of its skip. */
export function SkipControl({
  run,
  step,
  running = false,
}: {
  run: RunningRun
  step: SkipStep
  running?: boolean
}) {
  const { actions } = useDashboard()
  const [sending, setSending] = useState(false)
  const shown = shownName(step)

  if (step.finishing)
    return (
      <ToneBadge
        tone="warning"
        small
        hint={`${shown} writes files of the repository, so it runs to its end: stopped halfway, it could leave them half written.`}
      >
        finishing, can&apos;t be interrupted
      </ToneBadge>
    )
  if (isSkipAsked(run, step.name))
    return <SkipAsked run={run} step={step} running={running} />
  if (!run.repoKey || !skipReaches(run, step.name)) return null

  const skip = async () => {
    setSending(true)
    await actions.skipStep(run, step.name)
    setSending(false)
  }
  return (
    <Hint
      text={`Skip ${shown}: it will not start, or is ended if it is running (one that writes files, such as a formatter, finishes)`}
    >
      <Button
        variant="ghost"
        size="xs"
        disabled={sending}
        aria-label={`Skip ${shown} in ${run.name}`}
        onClick={skip}
      >
        skip
      </Button>
    </Hint>
  )
}
