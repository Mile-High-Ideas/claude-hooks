import { useDashboard } from "@/components/dashboard/dashboard-context"
import { CloudSheet } from "@/components/dashboard/cloud-sheet"
import { SidePanel } from "@/components/dashboard/side-panel"
import {
  AbandonedSummary,
  FinishedSummary,
} from "@/components/dashboard/ended-summary"
import { RunProblem } from "@/components/dashboard/run-problem"
import { RunTabs } from "@/components/dashboard/run-tabs"
import { RunningSummary } from "@/components/dashboard/running-summary"
import { WaitingDetails } from "@/components/dashboard/waiting-details"
import { WhereBadge } from "@/components/dashboard/where-badge"
import { Empty, EmptyDescription } from "@/components/ui/empty"
import { runKey } from "@/lib/runs"
import { findRun, type Found, type Selection } from "@/lib/selection"

function Body({ found }: { found: Found }) {
  if (found.kind === "waiting") return <WaitingDetails run={found.run} />
  return (
    <>
      <div className="flex flex-col gap-3 px-4">
        {found.kind === "running" && <RunningSummary run={found.run} />}
        {found.kind === "abandoned" && <AbandonedSummary run={found.run} />}
        {found.kind === "finished" && <FinishedSummary run={found.run} />}
      </div>
      <RunTabs found={found} />
    </>
  )
}

/** Everything about one run, wherever it is in the queue. */
export function RunSheet({
  selection,
  open,
  onOpenChange,
}: {
  selection: Selection | null
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { state } = useDashboard()
  if (!selection) return null
  if (selection.cloudId)
    return (
      <CloudSheet
        id={selection.cloudId}
        name={selection.name}
        open={open}
        onOpenChange={onOpenChange}
      />
    )
  const found = findRun(state, selection)
  const about = [found?.run.branch, found?.run.subject].filter(Boolean)
  return (
    <SidePanel
      open={open}
      onOpenChange={onOpenChange}
      title={
        <>
          {selection.name}
          <WhereBadge where={found?.run.where} />
        </>
      }
      description={about.join(" · ") || "No branch or subject yet"}
    >
      {selection && !selection.finishedId && (
        <div className="px-4 empty:hidden">
          <RunProblem run={selection} />
        </div>
      )}
      {found ? (
        <Body key={selection.finishedId ?? runKey(selection)} found={found} />
      ) : (
        <Empty>
          <EmptyDescription>
            This run is no longer in the queue or the recent results.
          </EmptyDescription>
        </Empty>
      )}
    </SidePanel>
  )
}
