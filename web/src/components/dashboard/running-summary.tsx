import {
  PauseAction,
  RequeueAction,
  RunningE2EActions,
  SkipRunningChecks,
  StopAction,
} from "@/components/dashboard/run-actions"
import {
  E2EAskedBadge,
  E2ESkippedBadge,
  PausedBadge,
  RepoTag,
  RequeuedBadge,
  SkippingBadge,
  StoppingBadge,
  TestModeBadge,
} from "@/components/dashboard/run-badges"
import { useDashboard } from "@/components/dashboard/dashboard-context"
import { RunningOnDemandActions } from "@/components/dashboard/on-demand-actions"
import { ToneBadge } from "@/components/dashboard/tone-badge"
import { Progress } from "@/components/ui/progress"
import { duration } from "@/lib/format"
import { progress } from "@/lib/runs"
import type { RunningRun } from "@/lib/types"

function place(run: RunningRun): string {
  if (!run.handedTo) return `slot-${run.slot}`
  return run.slot
    ? `on ${run.handedTo}, slot-${run.slot} handed back`
    : `on ${run.handedTo}`
}

/** A running commit's state and what can be done about it. */
export function RunningSummary({ run }: { run: RunningRun }) {
  const { state } = useDashboard()
  const { done, total, percent } = progress(run)
  return (
    <>
      <div className="flex flex-wrap gap-1.5">
        <RepoTag repo={run.repo} />
        <TestModeBadge mode={run.testMode} />
        {run.steps.some((s) => s.result === "failed") && (
          <ToneBadge tone="failure">a step failed</ToneBadge>
        )}
        <PausedBadge pausedAt={run.pausedAt} nowMs={state.generatedAt} />
        <StoppingBadge run={run} nowMs={state.generatedAt} />
        <SkippingBadge run={run} />
        <E2ESkippedBadge skip={run.e2eSkip} />
        <E2EAskedBadge ask={run.e2eAsk} onDemand={run.onDemand} />
        <RequeuedBadge times={run.requeues} />
      </div>
      <div className="flex flex-col gap-1.5">
        <Progress
          value={percent}
          aria-label={`${done} of about ${total} steps done`}
        />
        <p className="text-xs text-muted-foreground">
          {done} of about {total} steps · {place(run)} · in slot{" "}
          {duration(run.elapsedMs)} · waited {duration(run.slotWaitMs)}
        </p>
      </div>
      <div className="flex flex-wrap gap-1.5">
        <RunningOnDemandActions run={run} />
        <RunningE2EActions run={run} />
        <SkipRunningChecks run={run} />
        <PauseAction run={run} />
        <RequeueAction run={run} />
        <StopAction
          run={run}
          label="Stop"
          hint="Abort this commit and free its slot"
        />
      </div>
    </>
  )
}
