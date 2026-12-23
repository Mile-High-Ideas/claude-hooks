import { cva } from "class-variance-authority"

import { CutText } from "@/components/dashboard/cut-text"
import { StepReportButton } from "@/components/dashboard/report-buttons"
import { StepDot } from "@/components/dashboard/step-dot"
import { StepWhereMark } from "@/components/dashboard/where-badge"
import { Empty, EmptyDescription } from "@/components/ui/empty"
import { duration } from "@/lib/format"
import {
  reasonText,
  shownName,
  timeline,
  TIMELINE_MIN_MS,
  type TimelineRow,
} from "@/lib/runs"
import type { ReportListing, Run, StepResult } from "@/lib/types"

const barVariants = cva("absolute inset-y-0.5 min-w-0.5 rounded-xs", {
  variants: {
    result: {
      passed: "bg-success",
      failed: "bg-destructive",
      warning: "bg-warning",
      running: "bg-running",
      ended: "bg-muted-foreground/60",
      skipped: "bg-muted-foreground/60",
    },
  },
})

const LEGEND: [StepResult, string][] = [
  ["passed", "passed"],
  ["warning", "warning"],
  ["failed", "failed"],
  ["running", "running"],
  ["ended", "setup / finish"],
]

function Row({
  run,
  row: { step, left, width, shownMs },
  listing,
  onOpenReport,
}: {
  run: Run
  row: TimelineRow
  listing: ReportListing | null
  onOpenReport: (path: string) => void
}) {
  return (
    <div className="grid grid-cols-[minmax(7rem,14rem)_minmax(4rem,1fr)_4rem_4rem] items-center gap-2 py-0.5">
      <div className="flex min-w-0 items-center gap-1.5">
        <StepWhereMark run={run.where} step={step.where} />
        <CutText text={shownName(step)} hint={reasonText(step)} />
      </div>
      <div className="relative h-3.5 rounded-sm bg-muted">
        <span
          className={barVariants({
            result: step.derived ? "ended" : step.result,
          })}
          style={{ left: `${left}%`, width: `${width}%` }}
        />
      </div>
      <span className="text-right font-mono text-xs text-muted-foreground tabular-nums">
        {duration(shownMs)}
      </span>
      <span>
        <StepReportButton step={step} listing={listing} onOpen={onOpenReport} />
      </span>
    </div>
  )
}

/** When each check ran; nowMs is null for a finished run. */
export function RunTimeline({
  run,
  nowMs,
  listing,
  onOpenReport,
}: {
  run: Run
  nowMs: number | null
  listing: ReportListing | null
  onOpenReport: (path: string) => void
}) {
  const view = timeline(run, nowMs)
  if (!view)
    return (
      <Empty>
        <EmptyDescription>No check has taken a second yet.</EmptyDescription>
      </Empty>
    )
  return (
    <div className="flex flex-col gap-3">
      <div>
        {view.rows.map((row) => (
          <Row
            key={`${row.step.name}#${row.step.seq}`}
            run={run}
            row={row}
            listing={listing}
            onOpenReport={onOpenReport}
          />
        ))}
      </div>
      <div className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground">
        <span>0 = slot taken</span>
        <span>full width = {duration(view.spanMs)}</span>
        {view.hidden > 0 && (
          <span>
            {view.hidden} steps under {duration(TIMELINE_MIN_MS)} not drawn
          </span>
        )}
        {LEGEND.map(([result, label]) => (
          <span key={label} className="inline-flex items-center gap-1.5">
            <StepDot result={result} />
            {label}
          </span>
        ))}
      </div>
    </div>
  )
}
