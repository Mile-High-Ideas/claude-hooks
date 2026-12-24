import { useState } from "react"

import { useDashboard } from "@/components/dashboard/dashboard-context"
import {
  E2EAskedBadge,
  E2ESkippedBadge,
  PausedBadge,
  RepoTag,
  SkippingBadge,
  StoppingBadge,
} from "@/components/dashboard/run-badges"
import { RunProblemBadge } from "@/components/dashboard/run-problem"
import { RunRow } from "@/components/dashboard/run-row"
import { Section } from "@/components/dashboard/section"
import { StepDot } from "@/components/dashboard/step-dot"
import { ToneBadge } from "@/components/dashboard/tone-badge"
import { WhereBadge } from "@/components/dashboard/where-badge"
import {
  Item,
  ItemActions,
  ItemContent,
  ItemDescription,
  ItemMedia,
  ItemTitle,
} from "@/components/ui/item"
import { Progress } from "@/components/ui/progress"
import { duration } from "@/lib/format"
import { currentSteps, progress, runKey, slotUse } from "@/lib/runs"
import type { QueueSlot, RunningRun } from "@/lib/types"

function RunningRow({
  run,
  dragging,
  onDropRun,
}: {
  run: RunningRun
  dragging: boolean
  onDropRun: () => void
}) {
  const { state } = useDashboard()
  const [over, setOver] = useState(false)
  const failing = run.steps.some((s) => s.result === "failed")
  const { done, total, percent } = progress(run)
  return (
    <RunRow
      run={run}
      media={<StepDot result={failing ? "failed" : "running"} />}
      badges={
        <>
          <WhereBadge where={run.where} />
          {failing && <ToneBadge tone="failure">a step failed</ToneBadge>}
          <PausedBadge pausedAt={run.pausedAt} nowMs={state.generatedAt} />
          <StoppingBadge run={run} nowMs={state.generatedAt} />
          <RunProblemBadge run={run} />
          <SkippingBadge run={run} />
          <E2ESkippedBadge skip={run.e2eSkip} />
          <E2EAskedBadge ask={run.e2eAsk} onDemand={run.onDemand} />
        </>
      }
      about={currentSteps(run)}
      aside={duration(run.elapsedMs)}
      footer={
        <Progress
          value={percent}
          aria-label={`${done} of about ${total} steps done`}
        />
      }
      className={
        dragging && over
          ? "outline-2 outline-running outline-dashed"
          : undefined
      }
      onDragOver={(event) => {
        if (!dragging) return
        event.preventDefault()
        setOver(true)
      }}
      onDragLeave={(event) => {
        if (!event.currentTarget.contains(event.relatedTarget as Node | null))
          setOver(false)
      }}
      onDrop={(event) => {
        setOver(false)
        if (!dragging) return
        event.preventDefault()
        onDropRun()
      }}
    />
  )
}

/**
 * A slot taken with `commit-queue acquire` has no run log, so all the page can
 * say is who holds it and for how long.
 */
function HeldRow({ slot }: { slot: QueueSlot }) {
  const { state } = useDashboard()
  return (
    <Item variant="outline" size="sm" role="listitem">
      <ItemMedia>
        <StepDot result="ended" />
      </ItemMedia>
      <ItemContent>
        <ItemTitle>
          {slot.owner}
          <WhereBadge where={slot.where} />
          <RepoTag repo={slot.repo} />
        </ItemTitle>
        <ItemDescription>
          Holds slot-{slot.slot} with commit-queue acquire, so there is no log
        </ItemDescription>
      </ItemContent>
      <ItemActions className="font-mono text-xs text-muted-foreground">
        {duration(state.generatedAt - slot.startedAt)}
      </ItemActions>
    </Item>
  )
}

/** The running commits; a waiting row dropped on one takes its slot. */
export function RunningSection({
  dragging,
  onSwap,
}: {
  dragging: boolean
  onSwap: (run: RunningRun) => void
}) {
  const { state } = useDashboard()
  const busy = state.running.length + state.heldWithoutRun.length
  return (
    <Section
      title="Running"
      note={slotUse(state)}
      empty={busy === 0 && "Nothing is committing."}
    >
      {state.running.map((run) => (
        <RunningRow
          key={runKey(run)}
          run={run}
          dragging={dragging}
          onDropRun={() => onSwap(run)}
        />
      ))}
      {state.heldWithoutRun.map((slot) => (
        <HeldRow key={`${slot.slot} ${slot.owner}`} slot={slot} />
      ))}
    </Section>
  )
}
