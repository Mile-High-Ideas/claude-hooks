import { ArrowDownIcon, ArrowUpIcon } from "lucide-react"

import { useDashboard } from "@/components/dashboard/dashboard-context"
import { Facts } from "@/components/dashboard/facts"
import {
  ResumeHeldAction,
  SkipWaitingChecks,
  StopAction,
  WaitingE2EActions,
} from "@/components/dashboard/run-actions"
import { WaitingOnDemandActions } from "@/components/dashboard/on-demand-actions"
import {
  E2EAskedBadge,
  E2ESkippedBadge,
} from "@/components/dashboard/run-badges"
import { TargetPicker } from "@/components/dashboard/target-picker"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { ButtonGroup } from "@/components/ui/button-group"
import { clock, duration } from "@/lib/format"
import { downTarget, nudged } from "@/lib/runs"
import type { WaitingRun } from "@/lib/types"

/** Moves a run up or down the line, as dragging its row does. */
function MoveButtons({ run }: { run: WaitingRun }) {
  const { state, actions } = useDashboard()
  const ids = state.waiting.map((w) => w.id)
  const up = nudged(ids, run.id, -1)
  const down = nudged(ids, run.id, 1)
  return (
    <ButtonGroup>
      <Button
        variant="outline"
        size="icon-sm"
        disabled={!up}
        aria-label={`Move ${run.name} up`}
        onClick={() => up && actions.reorder(up)}
      >
        <ArrowUpIcon />
      </Button>
      <Button
        variant="outline"
        size="icon-sm"
        disabled={!down}
        aria-label={`Move ${run.name} down`}
        onClick={() => down && actions.reorder(down)}
      >
        <ArrowDownIcon />
      </Button>
    </ButtonGroup>
  )
}

/** Why a run that could start does not. */
function HeldNotes({ run }: { run: WaitingRun }) {
  const { state } = useDashboard()
  const down = downTarget(state, run)
  return (
    <>
      {Boolean(run.heldAt) && (
        <Alert>
          <AlertTitle>
            On hold for {duration(state.generatedAt - (run.heldAt ?? 0))}
          </AlertTitle>
          <AlertDescription>
            Nothing else was waiting that could take its place. Resume lets it
            run.
          </AlertDescription>
        </Alert>
      )}
      {down && (
        <Alert>
          <AlertTitle>{down.label} doesn&apos;t answer</AlertTitle>
          <AlertDescription>
            It starts once {down.label} answers. Pick another target or Auto to
            run it sooner.
          </AlertDescription>
        </Alert>
      )}
    </>
  )
}

/** A waiting commit and what can be done about it. */
export function WaitingDetails({ run }: { run: WaitingRun }) {
  return (
    <div className="flex flex-col gap-4 overflow-y-auto px-4 pb-4">
      <HeldNotes run={run} />
      <div className="flex flex-wrap items-center gap-1.5">
        <MoveButtons run={run} />
        <TargetPicker run={run} />
        <ResumeHeldAction run={run} />
        <WaitingOnDemandActions run={run} />
        <WaitingE2EActions run={run} />
        <SkipWaitingChecks run={run} />
        <StopAction
          run={run}
          label="Cancel"
          hint="Take this run out of the line"
        />
      </div>
      <Facts
        facts={[
          ["Position", `#${run.position}`],
          ["Repo", run.repo],
          ["Queued", clock(run.queuedAt)],
          ["Waiting", duration(run.waitMs)],
          ["Asked for", run.e2eAsk && <E2EAskedBadge ask={run.e2eAsk} />],
          ["Skipped", run.e2eSkip && <E2ESkippedBadge skip={run.e2eSkip} />],
        ]}
      />
    </div>
  )
}
