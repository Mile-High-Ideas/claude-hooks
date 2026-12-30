import type { ReactNode } from "react"

import { CutText } from "@/components/dashboard/cut-text"
import { StepReportButton } from "@/components/dashboard/report-buttons"
import { SkipControl } from "@/components/dashboard/skip-control"
import { StepDot } from "@/components/dashboard/step-dot"
import { StepWhereMark } from "@/components/dashboard/where-badge"
import {
  Item,
  ItemActions,
  ItemContent,
  ItemGroup,
  ItemMedia,
} from "@/components/ui/item"
import { duration } from "@/lib/format"
import { gridSteps, isSkipAsked, shownName } from "@/lib/runs"
import type {
  LiveStep,
  PendingStep,
  ReportListing,
  RunningRun,
  StepResult,
} from "@/lib/types"

function StepRow({
  step,
  result,
  notes,
  hint,
  children,
}: {
  step: { name: string; label?: string }
  result: StepResult | "pending"
  notes: (string | false | null | undefined)[]
  hint?: string
  children: ReactNode
}) {
  return (
    <Item size="xs" role="listitem" className="py-1">
      <ItemMedia>
        <StepDot result={result} label={result} />
      </ItemMedia>
      <ItemContent className="min-w-40">
        <CutText
          text={shownName(step)}
          hint={hint}
          className={result === "running" ? "font-medium" : undefined}
        />
        {notes.filter(Boolean).map((note) => (
          <span key={String(note)} className="text-xs text-muted-foreground">
            {note}
          </span>
        ))}
      </ItemContent>
      <ItemActions>{children}</ItemActions>
    </Item>
  )
}

function Time({ children }: { children: ReactNode }) {
  return (
    <span className="font-mono text-xs whitespace-nowrap text-muted-foreground tabular-nums">
      {children}
    </span>
  )
}

function stepTime(step: LiveStep): string {
  if (step.result !== "running") return duration(step.durationMs)
  const typical =
    step.typicalMs === null ? "" : ` / ${duration(step.typicalMs)}`
  return duration(step.elapsedMs) + typical
}

function pendingTime(run: RunningRun, step: PendingStep): string {
  if (step.typicalMs === null || isSkipAsked(run, step.name)) return ""
  return `~${duration(step.typicalMs)}`
}

/**
 * A running commit's checks: running ones first, the ones to come last.
 * readOnly leaves out the skip buttons.
 */
export function StepList({
  run,
  listing,
  onOpenReport,
  readOnly = false,
}: {
  run: RunningRun
  listing: ReportListing | null
  onOpenReport: (path: string) => void
  readOnly?: boolean
}) {
  return (
    <ItemGroup className="gap-0 has-data-[size=xs]:gap-0">
      {gridSteps(run.steps).map((step) => {
        const running = step.result === "running"
        const endedWhy = step.result === "ended" ? step.note : null
        return (
          <StepRow
            key={`${step.name}#${step.seq}`}
            step={step}
            result={step.result}
            notes={[endedWhy || step.reason]}
            hint={step.note ?? undefined}
          >
            <StepWhereMark run={run.where} step={step.where} />
            {running && !readOnly && (
              <SkipControl run={run} step={step} running />
            )}
            <Time>{stepTime(step)}</Time>
            <StepReportButton
              step={step}
              listing={listing}
              onOpen={onOpenReport}
            />
          </StepRow>
        )
      })}
      {run.pending.map((step) => (
        <StepRow
          key={`pending ${step.name}`}
          step={step}
          result="pending"
          notes={[
            step.slotHolders &&
              `waiting for an e2e slot, held by ${step.slotHolders}`,
            step.reason,
          ]}
        >
          <StepWhereMark run={run.where} step={step.where} />
          {!readOnly && <SkipControl run={run} step={step} />}
          <Time>{pendingTime(run, step)}</Time>
        </StepRow>
      ))}
    </ItemGroup>
  )
}
